// greeter/bin/nvidia-nodes: the NVIDIA device files greetd creates before
// the login screen, checked with a fake /proc/driver/nvidia and a fake
// nvidia-modprobe that records how it was called.
const test = require("node:test");
const assert = require("node:assert");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { execFileSync } = require("node:child_process");

const script = path.join(__dirname, "..", "bin", "nvidia-nodes");

function setup({ loaded = true, minors = [0], caps = [] } = {}) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "nvnodes-"));
    const proc = path.join(dir, "proc");
    fs.mkdirSync(proc);
    if (loaded) fs.writeFileSync(path.join(proc, "version"), "NVRM version: 595\n");
    minors.forEach((m, i) => {
        const g = path.join(proc, "gpus", "0000:0" + i + ":00.0");
        fs.mkdirSync(g, { recursive: true });
        fs.writeFileSync(path.join(g, "information"), "Model: Test\nIRQ: 10\nDevice Minor: " + m + "\nBus Type: PCIe\n");
    });
    for (const c of caps) {
        const p = path.join(proc, "capabilities", "mig", c);
        fs.mkdirSync(path.dirname(p), { recursive: true });
        fs.writeFileSync(p, "");
    }
    const log = path.join(dir, "calls");
    const fake = path.join(dir, "nvidia-modprobe");
    fs.writeFileSync(fake, "#!/bin/sh\necho \"$*\" >>" + JSON.stringify(log) + "\n");
    fs.chmodSync(fake, 0o755);
    return { dir, proc, fake, log };
}

function run(s) {
    execFileSync("/bin/sh", [script], { env: { PATH: process.env.PATH, BASALT_NVIDIA_PROC: s.proc, BASALT_NVIDIA_MODPROBE: s.fake } });
    return fs.existsSync(s.log) ? fs.readFileSync(s.log, "utf8").trim().split("\n") : [];
}

test("nothing when the NVIDIA module is not loaded", () => {
    assert.deepStrictEqual(run(setup({ loaded: false })), []);
});

test("every GPU, modeset, uvm and the capability files", () => {
    const calls = run(setup({ minors: [0, 1], caps: ["config", "monitor"] }));
    assert.deepStrictEqual(calls, [
        "-c 0 -c 1",
        "-m",
        "-u -c 0",
        "-f " + calls[3].slice(3),
        "-f " + calls[4].slice(3),
    ]);
    assert.match(calls[3], /capabilities\/mig\/config$/);
    assert.match(calls[4], /capabilities\/mig\/monitor$/);
});

test("minor 0 when the driver lists no GPU yet", () => {
    assert.deepStrictEqual(run(setup({ minors: [] })), ["-c 0", "-m", "-u -c 0"]);
});

test("never fails greetd, even when nvidia-modprobe fails", () => {
    const s = setup();
    fs.writeFileSync(s.fake, "#!/bin/sh\nexit 1\n");
    assert.doesNotThrow(() => run(s));
});
