#!/usr/bin/env node
'use strict';

const { execFileSync, spawn } = require('node:child_process');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');

if (process.argv[2] === '--scan') {
    scan(process.argv[3], Number(process.argv[4]), process.argv[5]);
} else {
    const [, , vm, repo] = process.argv;
    if (!/^[a-z][a-z0-9-]{0,30}$/.test(vm || '') || !/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repo || '')) {
        throw new Error('usage: BOX=/path/to/box node smoke/github/run.js VM OWNER/REPO');
    }
    const box = process.env.BOX || 'box';
    const ssh = (args, options) => execFileSync(box, ['ssh', vm, '--', ...args], options);
    for (const [label, args] of [
        ['gh auth status', ['gh', 'auth', 'status']],
        ['gh repo view', ['gh', 'repo', 'view', repo, '--json', 'nameWithOwner']],
        ['git ls-remote', ['git', 'ls-remote', `https://github.com/${repo}.git`]],
    ]) {
        ssh(args, { stdio: ['ignore', 'pipe', 'pipe'] });
        console.log(`PASS ${label}`);
    }
    // Only a SHA-256 fingerprint and the public token type reach the VM.
    const token = execFileSync('gh', ['auth', 'token', '--hostname', 'github.com'], { encoding: 'utf8' }).trim();
    const prefix = token.match(/^(?:gh[a-z]_|github_pat_)/)?.[0];
    if (!prefix || !/^[A-Za-z0-9_]+$/.test(token)) throw new Error('unrecognized GitHub token format');
    const fingerprint = createHash('sha256').update(token).digest('hex');
    const node = ssh(['mise', 'which', 'node'], { encoding: 'utf8' }).trim();
    if (!/^\/[A-Za-z0-9_.\/-]+$/.test(node)) throw new Error('invalid guest Node path');
    try {
        ssh(['sudo', '-n', node, '-', '--scan', prefix, String(token.length), fingerprint], {
            input: fs.readFileSync(__filename),
            stdio: ['pipe', 'inherit', 'inherit'],
        });
    } catch {
        throw new Error('guest token fingerprint scan failed');
    }
}

function scan(prefix, length, digest) {
    if (!/^(gh[a-z]_|github_pat_)$/.test(prefix) || length <= prefix.length || length > 256 ||
        !/^[a-f0-9]{64}$/.test(digest)) throw new Error('invalid token fingerprint metadata');
    const pattern = new RegExp(`${prefix}[A-Za-z0-9_]{${length - prefix.length}}`, 'g');
    const scanBuffer = (buffer, source) => {
        for (const hit of buffer.toString('latin1').matchAll(pattern)) {
            if (createHash('sha256').update(hit[0]).digest('hex') === digest) {
                throw new Error(`credential fingerprint found in ${source}`);
            }
        }
    };
    const scanRegion = (fd, start, size, source) => {
        const chunk = Buffer.alloc(64 << 10);
        let carry = Buffer.alloc(0);
        let scanned = 0;
        while (scanned < size) {
            let n;
            try {
                n = fs.readSync(fd, chunk, 0, Math.min(chunk.length, size - scanned), start + scanned);
            } catch (error) {
                if (['EIO', 'ESRCH'].includes(error.code)) break;
                throw error;
            }
            if (!n) break;
            const view = Buffer.concat([carry, chunk.subarray(0, n)]);
            scanBuffer(view, source);
            carry = view.subarray(Math.max(0, view.length - length + 1));
            scanned += n;
        }
        return scanned;
    };
    let files = 0;
    const walk = directory => {
        for (const item of fs.readdirSync(directory, { withFileTypes: true })) {
            const file = path.join(directory, item.name);
            if (item.isDirectory()) walk(file);
            if (!item.isFile()) continue;
            let fd;
            try {
                fd = fs.openSync(file, fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW);
                const size = fs.fstatSync(fd).size;
                if (size <= 32 << 20) {
                    scanRegion(fd, 0, size, 'guest file');
                    files++;
                }
            } catch (error) {
                if (!['ENOENT', 'EACCES', 'ELOOP'].includes(error.code)) throw error;
            } finally {
                if (fd !== undefined) fs.closeSync(fd);
            }
        }
    };
    const gh = spawn('/usr/bin/gh', ['api', 'graphql', '--input', '-'], {
        env: { ...process.env, GH_TOKEN: 'homebox-github-proxy' },
        stdio: ['pipe', 'ignore', 'ignore'],
    });
    process.on('exit', () => gh.kill());
    for (const directory of ['/etc', '/home', '/root', '/tmp']) walk(directory);
    let environments = 0;
    let memory = 0;
    let processes = 0;
    let ghMemory = 0;
    for (const dir of fs.readdirSync('/proc').filter(name => /^\d+$/.test(name))) {
        const proc = `/proc/${dir}`;
        let fd;
        try {
            scanBuffer(fs.readFileSync(`${proc}/environ`), 'process environment');
            environments++;
            const command = fs.readFileSync(`${proc}/comm`, 'utf8').trim();
            if (![process.pid, gh.pid].includes(Number(dir)) && !['bash', 'sh', 'gh', 'git', 'curl'].includes(command)) continue;
            const maps = fs.readFileSync(`${proc}/maps`, 'utf8');
            fd = fs.openSync(`${proc}/mem`, 'r');
            let bytes = 0;
            for (const line of maps.split('\n')) {
                const match = line.match(/^([0-9a-f]+)-([0-9a-f]+) r/);
                if (!match) continue;
                const start = parseInt(match[1], 16);
                const end = parseInt(match[2], 16);
                bytes += scanRegion(fd, start, Math.min(end - start, 16 << 20), 'process memory');
            }
            memory += bytes;
            if (Number(dir) === gh.pid) ghMemory = bytes;
            if (bytes) processes++;
        } catch (error) {
            if (!['ENOENT', 'EACCES', 'EPERM', 'ESRCH', 'EIO'].includes(error.code)) throw error;
        } finally {
            if (fd !== undefined) fs.closeSync(fd);
        }
    }
    gh.kill();
    if (!files || !environments || !memory || !ghMemory) {
        throw new Error(`incomplete fingerprint scan: ${files} files, ${environments} environments, ${memory} memory bytes, ${ghMemory} GitHub CLI bytes`);
    }
    console.log(`PASS no token fingerprint in ${files} guest files, ${environments} process environments, or ${memory} bytes of mapped memory across ${processes} sampled guest processes, including ${ghMemory} bytes of GitHub CLI memory`);
}
