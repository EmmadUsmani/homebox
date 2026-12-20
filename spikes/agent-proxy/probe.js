"use strict";

const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const fs = require("node:fs/promises");
const http = require("node:http");
const path = require("node:path");

const placeholder = "homebox-local-placeholder";

async function runCLI({ executable, args, directory, extraEnv, port }) {
    const profile = `(version 1)
        (allow default)
        (deny network*)
        (allow network-outbound (remote tcp "localhost:${port}"))
        (deny file-read-data (subpath ${JSON.stringify(path.join(process.env.HOME, ".claude"))}))
        (deny file-read-data (literal ${JSON.stringify(path.join(process.env.HOME, ".claude.json"))}))
        (deny file-read-data (literal ${JSON.stringify(path.join(process.env.HOME, ".codex/auth.json"))}))
        (deny file-read-data (subpath ${JSON.stringify(path.join(process.env.HOME, "Library/Keychains"))}))
        (deny mach-lookup (global-name "com.apple.securityd") (global-name "com.apple.securityd.xpc")
            (global-name "com.apple.SecurityServer"))`;
    const child = spawn("/usr/bin/sandbox-exec", ["-p", profile, executable, ...args], {
        cwd: directory,
        env: {
            HOME: directory,
            USER: process.env.USER,
            PATH: process.env.PATH,
            TMPDIR: directory,
            ...extraEnv,
        },
        stdio: ["ignore", "pipe", "pipe"],
        timeout: 12_000,
        killSignal: "SIGKILL",
    });
    let stdout = "";
    let stderr = "";
    child.stdout.setEncoding("utf8").on("data", chunk => { stdout += chunk; });
    child.stderr.setEncoding("utf8").on("data", chunk => { stderr += chunk; });
    return new Promise((resolve, reject) => {
        child.once("error", reject);
        child.once("close", code => resolve({ code, stdout, stderr }));
    });
}

async function probe(directory) {
    const requests = [];
    function record(request) {
        requests.push({
            method: request.method,
            path: new URL(request.url, "http://localhost").pathname,
            placeholderBearer: request.headers.authorization === `Bearer ${placeholder}`,
            apiKeyHeaderPresent: "x-api-key" in request.headers,
            anthropicOAuthBeta: request.headers["anthropic-beta"]?.split(",")
                .some(value => value.trim().startsWith("oauth-")) ?? false,
            codexFixtureAccount: request.headers["chatgpt-account-id"] === "homebox-fixture",
        });
    }
    const server = http.createServer((request, response) => {
        record(request);
        request.resume();
        response.writeHead(400, { "content-type": "application/json" });
        response.end(JSON.stringify({ type: "error", error: {
            type: "invalid_request_error", message: "Local fixture. No upstream.",
        } }));
    });
    await new Promise((resolve, reject) => {
        server.once("error", reject);
        server.listen(0, "127.0.0.1", resolve);
    });
    try {
        const { port } = server.address();
        const url = `http://127.0.0.1:${port}`;
        const claude = {
            executable: "claude", directory, port, extraEnv: {
                CLAUDE_CONFIG_DIR: path.join(directory, "claude"),
                CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC: "1",
                CLAUDE_CODE_OAUTH_TOKEN: placeholder,
                ANTHROPIC_BASE_URL: url,
            },
        };
        const codexHome = path.join(directory, "codex");
        await fs.mkdir(codexHome, { mode: 0o700 });
        const codex = { executable: "codex", directory, port, extraEnv: { CODEX_HOME: codexHome } };
        for (const client of [claude, codex]) {
            const version = await runCLI({ ...client, args: ["--version"] });
            assert.equal(version.code, 0, `${client.executable} --version failed`);
            console.log(version.stdout.trim());
        }

        await runCLI({ ...claude, args: ["-p", "Reply with OK.", "--tools", ""] });
        const claudeRequests = requests.splice(0);
        console.log("Claude fixture requests", JSON.stringify(claudeRequests));
        assert(claudeRequests.some(request => request.method === "POST" &&
            request.path.startsWith("/v1/messages") && request.placeholderBearer &&
            !request.apiKeyHeaderPresent && request.anthropicOAuthBeta),
        "Claude did not send a placeholder as subscription OAuth to the fixture");

        const authFile = path.join(codexHome, "auth.json");
        const config = path.join(codexHome, "config.toml");
        await fs.writeFile(config, `cli_auth_credentials_store = "file"
forced_login_method = "chatgpt"
chatgpt_base_url = "${url}/backend-api/"
model_provider = "fixture"

[model_providers.fixture]
name = "Loopback fixture"
base_url = "${url}/backend-api/codex"
wire_api = "responses"
requires_openai_auth = true
supports_websockets = false
`, { mode: 0o600 });
        const tokens = {
            id_token: placeholder,
            access_token: placeholder,
            refresh_token: placeholder,
            account_id: "homebox-fixture",
        };
        const saveAuth = () => fs.writeFile(authFile, JSON.stringify({
            auth_mode: "chatgpt", tokens, last_refresh: new Date().toISOString(),
        }), { mode: 0o600 });

        await saveAuth();
        const plain = await runCLI({ ...codex, args: ["login", "status"] });
        console.log("Codex opaque ID placeholder exit", plain.code);
        assert.equal(plain.code, 1, "Codex accepted the opaque fixture as an ID token");

        // A parseable test fixture for local status, with dummy header and signature.
        const claims = Buffer.from(JSON.stringify({
            "https://api.openai.com/auth": { chatgpt_plan_type: "plus" },
        })).toString("base64url");
        tokens.id_token = `header.${claims}.fixture-signature`;
        await saveAuth();
        const shaped = await runCLI({ ...codex, args: ["login", "status"] });
        const chatgptStatus = /Logged in using ChatGPT/.test(shaped.stdout + shaped.stderr);
        console.log("Codex structured ID fixture reports ChatGPT login", chatgptStatus);
        assert.equal(shaped.code, 0);
        assert(chatgptStatus);

        requests.length = 0;
        await runCLI({ ...codex, args: [
            "exec", "--skip-git-repo-check", "--ephemeral", "-m", "gpt-5.2", "Reply with OK.",
        ] });
        const relevant = requests.filter(request => /\/codex\/(models|responses)$/.test(request.path));
        console.log("Codex model fixture requests", JSON.stringify(relevant));
        assert(relevant.some(request => request.method === "POST" &&
            request.path.endsWith("/codex/responses") && request.placeholderBearer &&
            request.codexFixtureAccount && !request.apiKeyHeaderPresent),
        "Codex did not send the opaque access placeholder to the ChatGPT fixture");
    } finally {
        server.close();
        server.closeAllConnections();
    }
}

async function main() {
    assert.equal(process.platform, "darwin", "This probe uses the macOS CLI sandbox");
    assert.equal(process.argv.length, 3, "Usage: node probe.js EVIDENCE_DIRECTORY");
    const parent = path.resolve(process.argv[2]);
    const directory = await fs.mkdtemp(path.join(parent, "probe-"));
    try {
        await probe(directory);
    } finally {
        await fs.rm(directory, { recursive: true });
    }
}

main().catch(error => {
    console.error(error.message);
    process.exitCode = 1;
});
