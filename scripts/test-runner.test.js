const assert = require("node:assert/strict");
const { test } = require("node:test");
const { desktopMode } = require("./test.js");

test("automatically selected desktop checks run on Linux and skip on macOS", () => {
    const change = { areas: [], tier: "change" };
    const full = { areas: [], tier: "full" };
    assert.equal(desktopMode(change, true, "linux"), "run");
    assert.equal(desktopMode(change, true, "darwin"), "skip");
    assert.equal(desktopMode(full, false, "linux"), "run");
    assert.equal(desktopMode(full, false, "darwin"), "skip");
    assert.equal(desktopMode(change, false, "darwin"), "");
});

test("explicit area selection overrides desktop defaults on macOS", () => {
    assert.equal(desktopMode({ areas: ["desktop"], tier: "change" }, false, "darwin"), "run");
    assert.equal(desktopMode({ areas: ["desktop"], tier: "full" }, false, "darwin"), "run");
    assert.equal(desktopMode({ areas: ["doctor"], tier: "full" }, true, "darwin"), "");
});
