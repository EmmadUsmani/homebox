const { spawn, spawnSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const imageFlags = "[--image NAME] [--image-home DIR] [--image-file FILE]";
const usage = `Usage:
  scripts/test.sh change|batch|full [--area AREA ...] [--match ERE] [--base REF] [--keep-vm] ${imageFlags}
  scripts/test.sh last
  scripts/test.sh bisect GOOD BAD change|batch|full [--area AREA ...] [--match ERE] ${imageFlags}`;
const tiers = ["change", "batch", "full"];
const root = process.env.HOMEBOX_TEST_CHECKOUT || path.resolve(__dirname, "..");
const history = path.join(root, "docs/test-runs.md");

function capture(command, args, options = {}) {
    return spawnSync(command, args, { encoding: "utf8", ...options });
}

function git(...args) {
    const result = capture("git", args);
    if (result.status !== 0) throw new Error(result.stderr?.trim() || "git failed");
    return result.stdout;
}

function parse(args) {
    const [tier, ...flags] = args;
    if (!tiers.includes(tier)) throw new Error(usage);
    const options = { tier, areas: [], base: "origin/main", match: "", keep: false };
    for (let i = 0; i < flags.length; i++) {
        const flag = flags[i];
        if (flag === "--keep-vm") {
            options.keep = true;
            continue;
        }
        const value = flags[++i];
        if (!value || value.startsWith("--")) throw new Error(usage);
        switch (flag) {
        case "--area": options.areas.push(value); break;
        case "--match": options.match = value; break;
        case "--base": options.base = value; break;
        case "--image": options.image = value; break;
        case "--image-home": options.imageHome = value; break;
        case "--image-file": options.imageFile = value; break;
        default: throw new Error(usage);
        }
    }
    if (options.match && ![0, 1].includes(capture("grep", ["-E", "--", options.match], { input: "" }).status)) {
        throw new Error("--match requires a valid extended regular expression");
    }
    return options;
}

function smokeAreas() {
    const smoke = path.join(root, "smoke");
    if (!fs.existsSync(smoke)) return [];
    return fs.readdirSync(smoke).filter(area => /^[a-z0-9-]+$/.test(area) &&
        fs.existsSync(path.join(smoke, area, "test.sh")));
}

function desktopMode({ areas, tier }, desktopTouched, platform = process.platform) {
    if (areas.length) return areas.includes("desktop") ? "run" : "";
    if (tier !== "full" && !desktopTouched) return "";
    return platform === "darwin" ? "skip" : "run";
}

function selection(options) {
    const available = smokeAreas();
    const allowed = [...available, "doctor", "e2e", "desktop"];
    const { areas, tier, base, match } = options;
    for (const area of areas) {
        if (!allowed.includes(area)) throw new Error(`Unknown area "${area}". Choose from ${allowed.join(", ")}.`);
    }
    const changed = tier === "change"
        ? git("diff", "--name-only", "--no-renames", "-z", git("merge-base", base, "HEAD").trim(), "--") +
            git("ls-files", "--others", "--exclude-standard", "-z")
        : "";
    const files = changed.split("\0").filter(Boolean);
    const touched = prefix => files.some(file => file.startsWith(prefix));
    const sharedSmoke = files.some(file => /^smoke\/(lib|run)\.sh$/.test(file));
    const guest = touched("guest/");
    const smoke = available.filter(area => areas.length ? areas.includes(area)
        : !["ios", "windows"].includes(area) && (tier !== "change" || sharedSmoke || touched(`smoke/${area}/`) ||
            (guest && ["os", "runtimes"].includes(area))));
    const profileMatch = path.join(root, "smoke/runtimes/profile-match");
    const runtimeMatch = tier === "change" && !areas.length && guest && !sharedSmoke && !touched("smoke/runtimes/") &&
        fs.existsSync(profileMatch) ? fs.readFileSync(profileMatch, "utf8").trim() : "";
    return {
        smoke, runtimeMatch, guest,
        doctor: areas.length ? areas.includes("doctor") : tier !== "change" || ["cmd/", "internal/"].some(touched),
        e2e: areas.length ? areas.includes("e2e") : tier !== "change" || touched("e2e/"),
        desktop: desktopMode(options, touched("desktop/")),
        scoped: areas.length > 0 || Boolean(match),
    };
}

async function runSuite(options) {
    const selected = selection(options);
    const { tier, match, keep } = options;
    const ios = selected.smoke.includes("ios");
    if (ios && (options.areas.length !== 1 || options.image || options.imageHome || options.imageFile)) {
        throw new Error("--area ios requires its own fresh macOS guest; run it alone without image flags");
    }
    const iosEnabled = ios && process.env.SMOKE_IOS === "1" &&
        process.platform === "darwin" && process.arch === "arm64";
    const windows = selected.smoke.includes("windows");
    if (windows && (options.areas.length !== 1 || options.image || options.imageHome || options.imageFile)) {
        throw new Error("--area windows requires its own fresh Windows guest; run it alone without image flags");
    }
    const windowsProfile = process.env.SMOKE_WINDOWS_PROFILE || "windows";
    if (windows && !["windows", "windows-11"].includes(windowsProfile)) {
        throw new Error("SMOKE_WINDOWS_PROFILE must be windows or windows-11");
    }
    const windowsEnabled = windows && process.env.SMOKE_WINDOWS === "1" &&
        process.platform === "linux" && process.arch === "x64";
    const nestedAndroid = process.platform === "linux" && selected.smoke.includes("android") &&
        process.env.SMOKE_ANDROID === "1";
    const disk = nestedAndroid ? "50" : tier !== "change" && options.areas.length === 0 ? "80" : "30";
    const androidMemory = process.env.SMOKE_ANDROID_MEMORY_GIB || "8";
    const vmSize = nestedAndroid ? ["--cpus", "4", "--memory", androidMemory, "--nested-virt"]
        : ["--cpus", "2", "--memory", selected.smoke.includes("containers") ? "6" : "4"];
    const freshVM = [...vmSize, "--disk", disk, "--force-provision"];
    const explicitImage = Boolean(options.image || options.imageHome || options.imageFile);
    const level = tier === "full" ? "full" : "quick";
    const areas = [...selected.smoke, ...["doctor", "e2e", "desktop"].filter(area => selected[area] && selected[area] !== "skip")];
    const revision = git("rev-parse", "--short=12", "HEAD").trim();
    const dirty = git("status", "--porcelain", "--", ".", ":(exclude)docs/test-runs.md").length > 0;
    const started = Date.now();
    const resultsRoot = path.resolve(process.env.SMOKE_RESULTS || ".smoke-results");
    fs.mkdirSync(resultsRoot, { recursive: true });
    const results = fs.mkdtempSync(path.join(resultsRoot, `${tier}-${new Date().toISOString().slice(0, 10)}-`));
    const steps = [];
    const linux = process.platform === "linux";
    const desktopScripts = path.join(root, "desktop/scripts");
    const desktopArtifacts = path.join(results, "desktop");
    let scratch;
    let active;
    let activeVerifier;
    let interrupted;
    let vmAttempted = false;
    const vm = process.env.HOMEBOX_TEST_VM_NAME ??
        (windows && windowsProfile === "windows-11" ? "demo-win11" : "settingsvm");
    const index = Number(process.env.HOMEBOX_TEST_INDEX || 70);
    let imageSource = "—";
    const env = { ...process.env };
    delete env.HOMEBOX_HOME;
    delete env.HOMEBOX_FIRST_INDEX;
    delete env.HOMEBOX_E2E_INDEX;

    function interrupt(signal) {
        interrupted = signal;
        // Native verifiers own app shutdown and pasteboard restoration.
        if (!activeVerifier) active?.kill(signal);
    }
    process.on("SIGINT", interrupt);
    process.on("SIGTERM", interrupt);

    const duration = start => `${((Date.now() - start) / 1000).toFixed(1)}s`;
    function report(name, status, elapsed, details = "") {
        steps.push({ name, status });
        console.log(`${status} ${name} (${elapsed})${details ? ` — ${details}` : ""}`);
        return status === "PASS";
    }

    async function command(commandName, args, commandEnv, log, input, nativeVerifier = false) {
        const fd = fs.openSync(log, "a", 0o600);
        try {
            return await new Promise(resolve => {
                active = spawn(commandName, args, {
                    env: commandEnv, stdio: [input ? "pipe" : "ignore", fd, fd], detached: nativeVerifier,
                });
                activeVerifier = nativeVerifier;
                if (input) {
                    active.stdin.on("error", () => {});
                    active.stdin.end(input);
                }
                active.on("error", error => fs.writeSync(fd, `${error.message}\n`));
                active.on("close", code => {
                    active = undefined;
                    activeVerifier = false;
                    resolve(code === 0);
                });
            });
        } finally {
            fs.closeSync(fd);
        }
    }

    async function step(name, action, classify = () => "PASS", cleanup = false) {
        if (interrupted && !cleanup) return report(name, "SKIP", "0.0s", "interrupted");
        const start = Date.now();
        const log = path.join(results, `${name}.log`);
        console.log(`Running ${name} (log: ${log})`);
        let status;
        try {
            const ok = await action(log);
            status = ok ? classify(fs.readFileSync(log, "utf8")) : "FAIL";
        } catch (error) {
            fs.appendFileSync(log, `${error.message}\n`);
            status = "FAIL";
        }
        if (status === "FAIL") console.error(fs.readFileSync(log, "utf8").trimEnd().split("\n").slice(-15).join("\n"));
        return report(name, status, duration(start));
    }

    const run = (name, executable, args, commandEnv = env) =>
        step(name, log => command(executable, args, commandEnv, log));
    const runNativeVerifier = (name, executable, args, commandEnv = env) =>
        step(name, log => command(executable, args, commandEnv, log, undefined, true));
    const box = (name, ...args) => run(name, env.BOX, args);

    const desktopBundle = path.join(root, "desktop/dist/homebox.app");
    function requireDesktopClosed() {
        const probe = capture("swift", ["-e", `
            import AppKit
            let bundle = URL(fileURLWithPath: CommandLine.arguments[1]).resolvingSymlinksInPath()
            let apps = NSRunningApplication.runningApplications(withBundleIdentifier: "dev.homebox.desktop")
            for app in apps where app.bundleURL?.resolvingSymlinksInPath() == bundle {
                print(app.processIdentifier)
            }
        `, desktopBundle]);
        if (probe.status !== 0) throw new Error(probe.stderr?.trim() || "Could not check for a running desktop app");
        const pids = probe.stdout.trim().split(/\s+/).filter(Boolean);
        if (pids.length) {
            throw new Error(`This app copy is already running (PID ${pids.join(", ")}). Close ${desktopBundle} before running desktop verification.`);
        }
    }

    console.log(`Selected ${tier} (${level} smoke): ${areas.join(", ") || "static checks only"}`);

    try {
        if (!/^[a-z][a-z0-9-]{0,30}$/.test(vm)) {
            throw new Error("HOMEBOX_TEST_VM_NAME must be a valid VM name");
        }
        if ((selected.e2e || selected.doctor || selected.smoke.length || selected.desktop === "run") &&
            (!Number.isInteger(index) || index < 1 || index > 99)) {
            throw new Error("HOMEBOX_TEST_INDEX must be an integer from 1 to 99");
        }
        if (selected.desktop === "run" && process.platform === "darwin") requireDesktopClosed();
        await step("gofmt", async log =>
            await command("gofmt", ["-l", "."], env, log) && fs.statSync(log).size === 0);
        await run("vet", "go", ["vet", "./..."]);
        await run("unit", "go", ["test", "./..."], { ...env, HOMEBOX_E2E: "0" });
        if (process.platform !== "win32" && fs.existsSync(path.join(root, "factory/run.test.js"))) {
            await run("factory", process.execPath, ["--test", "factory/run.test.js"]);
        }
        if (fs.existsSync(path.join(root, "scripts/test-runner.test.js"))) {
            await run("test-runner", process.execPath, ["--test", "scripts/test-runner.test.js"]);
        }
        await run("doc-links", process.execPath, ["scripts/check-doc-links.js"]);
        await step("shellcheck", async log => {
            const files = git("ls-files", "--cached", "--others", "--exclude-standard", "-z", "--", "*.sh")
                .split("\0").filter(file => file && fs.existsSync(file));
            if (!files.length) {
                fs.writeFileSync(log, "");
                return true;
            }
            return command("shellcheck", ["-x", "-P", "SCRIPTDIR", "--", ...files], env, log);
        });

        if (selected.e2e) {
            await run("e2e", "go", ["test", "-v", "-count=1", "-timeout=45m", "./e2e/..."], { ...env, HOMEBOX_E2E: "1", HOMEBOX_E2E_INDEX: String(index) });
        }
        if (selected.desktop === "skip") {
            report("desktop", "SKIP", "0.0s", "run desktop checks on the Ubuntu host");
        }
        if (selected.desktop === "run") {
            const built = await run("desktop-build", "node", ["desktop/scripts/build.js"]);
            if (built && !interrupted && process.platform === "darwin") {
                const permission = capture("swift", ["-e", "import ApplicationServices; print(AXIsProcessTrusted())"]);
                if (permission.status !== 0) {
                    report("desktop-accessibility", "FAIL", "0.0s", permission.stderr?.trim() || "Swift probe failed");
                } else if (permission.stdout.trim() !== "true") {
                    report("desktop-verification", "SKIP", "0.0s", "grant Accessibility to the terminal or runner on this Mac");
                } else {
                    selected.desktopUI = true;
                    await runNativeVerifier("desktop-viewer", "node", ["desktop/scripts/verify-desktop-isolation.js"]);
                }
            } else if (built && !interrupted && linux) {
                if (!fs.existsSync(path.join(desktopScripts, "verify-linux.js"))) {
                    report("desktop-verification", "SKIP", "0.0s", "this checkout predates the Linux verifier");
                } else if (capture("sh", ["-c", "command -v xvfb-run && command -v dbus-run-session"]).status !== 0) {
                    report("desktop-verification", "SKIP", "0.0s", "run ./scripts/setup-ubuntu.sh for Xvfb and D-Bus");
                } else {
                    fs.mkdirSync(desktopArtifacts);
                    await linuxVerifier("desktop-viewer", "verify-desktop-isolation-linux.js", [
                        path.join(desktopArtifacts, "viewer"), "--replace-clipboard",
                    ]);
                    await linuxVerifier("desktop-linux", "verify-linux.js", [path.join(desktopArtifacts, "app")]);
                    if (tier === "full") {
                        const lifecyclePassed = await linuxVerifier("desktop-linux-lifecycle", "verify-linux.js", [
                            path.join(desktopArtifacts, "lifecycle"),
                            path.join(root, "desktop/dist/homebox-linux/homebox"), "--create-delete",
                        ], {
                            ...env, HOMEBOX_FIRST_INDEX: String(index), GDK_DEBUG: "no-portals",
                            HOMEBOX_VERIFY_NATIVE_DIALOGS: "1", HOMEBOX_VERIFY_CLIPBOARD: "1",
                        });
                        if (lifecyclePassed) imageSource = "GUI profile base";
                    }
                    // Full Linux verification exercises the VM-backed tabs on the
                    // GUI-created VM. Keep the CLI fixture for explicit image runs.
                    selected.desktopUI = tier !== "full" || explicitImage || keep;
                }
            }
        }

        if (ios && !iosEnabled) {
            report("ios", "SKIP", "0.0s", "requires an Apple silicon Mac and SMOKE_IOS=1");
        } else if (windows && !windowsEnabled) {
            report("windows", "SKIP", "0.0s", "requires x86-64 Linux and SMOKE_WINDOWS=1");
        } else if (selected.smoke.length || selected.doctor || selected.desktopUI) {
            if (!["darwin", "linux"].includes(process.platform)) throw new Error("VM checks require a macOS or Linux homebox host");
            if (interrupted) throw new Error("interrupted before VM setup");
            scratch = fs.mkdtempSync(path.join(os.homedir(), ".hb-w-"));
            env.HOMEBOX_HOME = path.join(scratch, "state");
            env.HOMEBOX_FIRST_INDEX = String(index);
            env.BOX = path.join(scratch, "box");
            const ready = await run("box-build", "go", ["build", "-o", env.BOX, "./cmd/box"]) &&
                await box("host-init", "host", "init");
            let booted = false;
            if (ready && !interrupted) {
                if (tier === "change" && selected.guest) console.log("Guest profile changed. Provisioning a fresh VM.");
                const useImage = !ios && !windows && (tier === "change" ? !selected.guest : explicitImage);
                let provisionArgs = freshVM;
                if (ios) {
                    const version = env.SMOKE_IOS_XCODE_VERSION || "27.2";
                    if (!/^[0-9]{1,3}\.[0-9]{1,3}(\.[0-9]{1,3})?$/.test(version)) {
                        throw new Error("SMOKE_IOS_XCODE_VERSION must be a release version");
                    }
                    const sourceCache = path.join(process.env.HOMEBOX_HOME || path.join(os.homedir(), ".homebox"),
                        "cache", "xcode", version);
                    const source = path.resolve(env.SMOKE_IOS_XCODE_SOURCE || path.join(sourceCache, "Xcode.xip"));
                    if (!fs.statSync(source, { throwIfNoEntry: false })) {
                        throw new Error(`Xcode source missing at ${source}`);
                    }
                    const bundle = path.join(sourceCache, "iOS.exportedBundle");
                    const runtime = env.SMOKE_IOS_RUNTIME || (fs.existsSync(bundle) ? bundle : path.join(sourceCache, "iOS.dmg"));
                    if (env.SMOKE_IOS_RUNTIME || fs.existsSync(runtime)) {
                        const cache = path.join(env.HOMEBOX_HOME, "cache", "xcode", version);
                        fs.mkdirSync(cache, { recursive: true, mode: 0o700 });
                        const isBundle = fs.statSync(runtime).isDirectory();
                        const target = path.join(cache, isBundle ? "iOS.exportedBundle" : "iOS.dmg");
                        fs.cpSync(runtime, target, { recursive: isBundle, mode: fs.constants.COPYFILE_FICLONE });
                    }
                    if (!await box("macos-base", "image", "rebuild", "--profile", "macos", "--disk", "80")) {
                        throw new Error("macOS checkpoint rebuild failed");
                    }
                    provisionArgs = ["--profile", "macos", "--cpus", "4", "--memory", "8", "--disk", "80",
                        "--xcode", version, "--xcode-source", source];
                }
                if (windows) {
                    const cpus = windowsProfile === "windows-11" && os.availableParallelism() >= 4 ? "4" : "2";
                    provisionArgs = ["--profile", windowsProfile, "--cpus", cpus, "--memory", "4", "--disk", "64"];
                }
                const imageArgs = useImage ? await smokeImage() : provisionArgs;
                if (!interrupted) {
                    if (imageArgs === provisionArgs) imageSource = ios ? "macOS checkpoint + Xcode" : "fresh";
                    if (ios) console.log(`box new started at epoch ${Math.floor(Date.now() / 1000)}`);
                    vmAttempted = true;
                    booted = await box("vm", "new", vm, ...imageArgs);
                }
            }
            if (!booted) {
                for (const area of [...selected.smoke, ...(selected.doctor ? ["doctor"] : []),
                    ...(selected.desktopUI ? ["desktop-vm"] : [])]) {
                    report(area, "SKIP", "0.0s", "VM unavailable");
                }
            } else {
                if (nestedAndroid) {
                    await box("android-kvm", "ssh", vm, "--",
                        'if test -c /dev/kvm; then sudo -n usermod -aG kvm "$(id -un)"; fi');
                }
                if (selected.doctor) await box("doctor", "doctor", vm);
                for (const area of selected.smoke) {
                    if (area === "windows") {
                        await run("windows", "smoke/windows/test.sh", [vm]);
                        continue;
                    }
                    await step(area, log => command("smoke/run.sh", [vm, area], {
                        ...env, SMOKE_RESULTS: path.join(results, "areas", area), SMOKE_LEVEL: level,
                        SMOKE_MATCH: match || (area === "runtimes" ? selected.runtimeMatch : ""),
                    }, log), output => /^PASS [^\d\n]/m.test(output) ? "PASS" : "SKIP");
                }
                if (selected.desktopUI) await desktopChecks();
            }
        }
    } catch (error) {
        report("runner", "FAIL", duration(started), error.message);
    } finally {
        try {
            if (vmAttempted && keep) {
                console.log(`Kept ${vm}: HOMEBOX_HOME="${env.HOMEBOX_HOME}" "${env.BOX}" rm -f ${vm}`);
            } else if (scratch) {
                const hasVM = ["boxes", "lima"].some(dir => fs.existsSync(path.join(env.HOMEBOX_HOME, dir, vm)));
                const removed = !vmAttempted || !hasVM ||
                    await step("cleanup", log => command(env.BOX, ["rm", "-f", vm], env, log), undefined, true);
                if (removed) fs.rmSync(scratch, { recursive: true, force: true });
                else console.error(`VM state kept for cleanup: ${env.HOMEBOX_HOME}`);
            }
        } catch (error) {
            report("cleanup", "FAIL", duration(started), error.message);
        }
        const totals = Object.fromEntries(["PASS", "FAIL", "SKIP"].map(status =>
            [status, steps.filter(step => step.status === status).length]));
        const outcome = totals.FAIL || interrupted ? "FAIL" : "PASS";
        const [model, version] = hostDetails();
        const row = `| ${new Date().toISOString()} | ${revision} | ${dirty ? "yes" : "no"} | ${model} | ${version} | ${tier} | ${selected.scoped ? "partial" : "default"} | ${areas.join(", ") || "static"} | ${outcome} | ${totals.PASS}/${totals.FAIL}/${totals.SKIP} | ${duration(started)} | ${imageSource.replaceAll("|", "\\|").replace(/[\r\n]/g, " ")} |\n`;
        console.log(`\n${row.trimEnd()}\nLogs: ${results}`);
        if (!process.env.HOMEBOX_TEST_CHECKOUT) fs.appendFileSync(history, row);
        process.exitCode = outcome === "FAIL" ? 1 : 0;
        if (process.env.HOMEBOX_TEST_CHECKOUT && match && selected.smoke.length &&
            selected.smoke.every(area => steps.some(step => step.name === area && step.status === "SKIP")) &&
            outcome === "PASS") {
            process.exitCode = 125;
        }
        if (interrupted) process.exitCode = interrupted === "SIGINT" ? 130 : 143;
    }

    async function smokeImage() {
        const image = options.image || process.env.HOMEBOX_SMOKE_IMAGE || "homebox-smoke";
        const sourceHome = path.resolve(options.imageHome || process.env.HOMEBOX_SMOKE_IMAGE_HOME ||
            path.join(os.homedir(), ".homebox"));
        const imageFile = options.imageFile || process.env.HOMEBOX_SMOKE_IMAGE_FILE;
        const source = imageFile ? path.resolve(imageFile) : sourceHome;
        const displaySource = source.startsWith(os.homedir() + path.sep) ? "~" + source.slice(os.homedir().length) : source;
        const log = path.join(results, "smoke-image.log");
        const flags = capture(env.BOX, ["new", "--help"], { env });
        const fallback = reason => {
            if (tier !== "change") throw new Error(reason);
            console.warn(`Warning: ${reason}. Provisioning a fresh VM.`);
            return freshVM;
        };

        if (!flags.stdout?.includes("--image")) return fallback("box image commands unavailable");
        console.log(`Preparing smoke image "${image}" from ${displaySource} (log: ${log})`);
        const stagingStarted = Date.now();
        let staged;
        if (imageFile) {
            staged = await command(env.BOX, ["image", "import", source, "--name", image], env, log);
        } else if (/^  copy\s/m.test(capture(env.BOX, ["image", "--help"], { env }).stdout || "")) {
            staged = await command(env.BOX, ["image", "copy", image, "--from-home", sourceHome], env, log);
        } else {
            // Bisect can run this runner against a box built before image copy.
            const archive = path.join(scratch, "smoke-image");
            const exported = await command(env.BOX, ["image", "export", image, archive],
                { ...env, HOMEBOX_HOME: sourceHome }, log);
            staged = exported && !interrupted && await command(env.BOX, ["image", "import", archive], env, log);
            fs.rmSync(archive, { force: true });
        }
        const warning = fs.readFileSync(log, "utf8").split("\n").find(line => line.startsWith("Warning: could not clone"));
        if (warning) console.warn(warning);
        if (!staged) return fallback(`could not stage smoke image from ${displaySource}; see ${log}`);
        console.log(`Prepared smoke image (${duration(stagingStarted)})`);

        const list = capture(env.BOX, ["image", "ls"], { env });
        const fields = list.stdout?.split("\n").map(line => line.trim().split(/\s+/))
            .find(([name]) => name === image);
        const digest = fields?.at(-1);
        if (list.status !== 0 || !/^[0-9a-f]{64}$/.test(digest)) {
            fs.appendFileSync(log, list.stderr || "Imported image digest unavailable\n");
            return fallback(`could not read the imported smoke image digest; see ${log}`);
        }
        imageSource = `${image} from ${displaySource} (disk SHA-256 ${digest})`;
        console.log(`Booting saved image ${imageSource}`);
        return ["--image", image, ...vmSize];
    }

    function linuxVerifier(name, script, args, settings = env) {
        return runNativeVerifier(name, "dbus-run-session", ["--", "xvfb-run", "-a", "node",
            path.join(desktopScripts, script), ...args], settings);
    }

    async function desktopChecks() {
        if (linux) {
            if (await box("desktop-install", "desktop", vm, "--install") &&
                await box("desktop-file-fixture", "ssh", vm, "--",
                    'printf "linux editor fixture\n" > "$HOME/homebox-linux-fixture.txt"')) {
                const settings = {
                    ...env, GDK_DEBUG: "no-portals", HOMEBOX_VERIFY_NATIVE_DIALOGS: "1",
                    HOMEBOX_VERIFY_CLIPBOARD: "1", HOMEBOX_VERIFY_LIFECYCLE: tier === "full" ? "1" : "0",
                };
                // Supply the verifier's disposable SSH fixture.
                delete settings.HOMEBOX_DESKTOP_SSH_CONFIG;
                delete settings.HOMEBOX_DESKTOP_SSH_KNOWN_HOSTS;
                delete settings.HOMEBOX_VERIFY_REMOTE_ALIAS;
                await linuxVerifier("desktop-linux-vm", "verify-linux.js", [
                    path.join(desktopArtifacts, "vm"), path.join(root, "desktop/dist/homebox-linux/homebox"), vm,
                ], settings);
            } else {
                report("desktop-linux-vm", "SKIP", "0.0s", "VM desktop preparation failed");
            }
            return;
        }

        const verify = async (stepName, script, ...args) => {
            requireDesktopClosed();
            await runNativeVerifier(stepName, "swift", [path.join(desktopScripts, script), desktopBundle, env.HOMEBOX_HOME, ...args]);
            requireDesktopClosed();
        };
        fs.mkdirSync(desktopArtifacts);
        await verify("desktop-files", "verify-files.swift", desktopArtifacts, "normal", `local=${vm}`);
        if (tier === "full") {
            if (await box("desktop-install", "desktop", vm, "--install") &&
                await box("desktop-deps", "ssh", vm, "--", "sudo -n apt-get update && sudo -n apt-get install -y xdotool")) {
                await verify("desktop-ui", "verify-desktop.swift", vm, desktopArtifacts);
            }
            // Settings changes the scratch VM's SSH host keys, so run it last.
            await verify("desktop-settings", "verify-settings.swift", vm, desktopArtifacts, String(20000 + 100 * index));
        }
    }
}

function hostDetails() {
    if (process.platform !== "linux") {
        return [capture("sysctl", ["-n", "hw.model"]).stdout?.trim() || os.arch(),
            capture("sw_vers", ["-productVersion"]).stdout?.trim() || "n/a"];
    }
    function read(file) {
        try {
            return fs.readFileSync(file, "utf8");
        } catch {
            return "";
        }
    }
    const model = read("/sys/devices/virtual/dmi/id/product_name").trim() || os.arch();
    const release = read("/etc/os-release").match(/^PRETTY_NAME=(.*)$/m)?.[1].replace(/^"|"$/g, "");
    return [model, release || `Linux ${os.release()}`].map(value => value.replace(/[|\r\n]/g, " "));
}

function last() {
    const rows = fs.readFileSync(history, "utf8").trimEnd().split("\n")
        .map(row => row.split("|").map(field => field.trim()))
        .sort((a, b) => (a[1] || "").localeCompare(b[1] || ""));
    for (const tier of tiers) {
        const passes = rows.filter(row => row[6] === tier && row[9] === "PASS");
        for (const scope of ["default", "partial"]) {
            const latest = passes.findLast(row => row[7] === scope);
            if (latest) {
                console.log(`${tier} (${scope})  ${latest[1]}  ${latest[2]}${latest[3] === "yes" ? " (dirty)" : ""}  ${latest[11]}`);
            } else if (scope === "default") {
                console.log(`${tier}  no passing default run recorded`);
            }
        }
    }
}

function bisect([good, bad, ...args]) {
    if (!good || !bad) throw new Error(usage);
    const options = parse(args);
    if (options.keep) throw new Error("--keep-vm is unavailable during bisect");
    const revisions = [good, bad].map(ref => git("rev-parse", "--verify", "--end-of-options", `${ref}^{commit}`).trim());
    const scratch = fs.mkdtempSync(path.join(os.tmpdir(), "homebox-bisect-"));
    const checkout = path.join(scratch, "checkout");
    const runner = path.join(scratch, "runner.js");
    fs.copyFileSync(__filename, runner);
    try {
        git("worktree", "add", "--quiet", "--detach", checkout, revisions[1]);
        const env = { ...process.env, HOMEBOX_TEST_CHECKOUT: checkout,
            SMOKE_RESULTS: path.resolve(process.env.SMOKE_RESULTS || ".smoke-results") };
        const run = args => capture("git", ["-C", checkout, "bisect", ...args], { stdio: "inherit", env });
        const start = run(["start", revisions[1], revisions[0]]);
        if (start.status !== 0) throw new Error("could not start git bisect");
        const base = options.tier === "change" && !args.includes("--base") ? ["--base", revisions[0]] : [];
        const result = run(["run", process.execPath, runner, ...args, ...base]);
        if (result.status !== 0) throw new Error("git bisect could not identify a unique first bad commit");
    } finally {
        if (fs.existsSync(checkout)) git("worktree", "remove", "--force", checkout);
        fs.rmSync(scratch, { recursive: true, force: true });
    }
}

async function main(args) {
    if (args[0] === "last" && args.length === 1) return last();
    if (args[0] === "bisect") return bisect(args.slice(1));
    await runSuite(parse(args));
}

module.exports = { desktopMode };

if (require.main === module) {
    process.chdir(root);
    main(process.argv.slice(2)).catch(error => {
        console.error(error.message);
        process.exitCode = process.env.HOMEBOX_TEST_CHECKOUT ? 125 : 2;
    });
}
