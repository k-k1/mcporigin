import { test, mock } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { readFileSync } from "node:fs";
import worker, { dispatch } from "./worker.mjs";

const config = readFileSync(new URL("./wrangler.toml", import.meta.url), "utf8");
// The [vars] the Worker is deployed with: what is tested is what is dispatched.
const vars = Object.fromEntries(
  [...config.split("[vars]")[1].split(/^\[/m)[0].matchAll(/^(\w+) = "([^"]*)"$/gm)].map((m) => [m[1], m[2]]),
);
const token = "github_pat_TESTONLY";
const env = { ...vars, GITHUB_TOKEN: token };

const answering = (status, body = null) => mock.fn(async () => new Response(body, { status }));

test("it dispatches the daily run of main as the cron trigger", async (t) => {
  const log = t.mock.method(console, "log", () => {});
  const send = answering(204);
  await dispatch(env, send);
  assert.equal(send.mock.callCount(), 1);
  const [url, init] = send.mock.calls[0].arguments;
  assert.equal(url, "https://api.github.com/repos/k-k1/mcporigin/actions/workflows/readings.yml/dispatches");
  assert.equal(init.method, "POST");
  assert.deepEqual(JSON.parse(init.body), { ref: "main", inputs: { trigger: "cron" } });
  assert.deepEqual(init.headers, {
    Authorization: `Bearer ${token}`,
    Accept: "application/vnd.github+json",
    "X-GitHub-Api-Version": "2022-11-28",
    "User-Agent": "mcporigin-scheduler (+https://mcporigin.dev)",
    "Content-Type": "application/json",
  });
  assert.equal(init.redirect, "manual");
  assert.ok(init.signal instanceof AbortSignal);
  assert.deepEqual(log.mock.calls.map((c) => c.arguments[0]), ["dispatched readings.yml@main: HTTP 204"]);
});

test("an answer that is not 2xx is an error, without the token", async (t) => {
  t.mock.method(console, "log", () => {});
  for (const status of [401, 403, 404, 422, 500]) {
    await assert.rejects(dispatch(env, answering(status, `{"message":"no, ${token}"}`)), (err) => {
      assert.match(err.message, new RegExp(`HTTP ${status} `));
      assert.match(err.message, /no, \[token\]/);
      assert.ok(!String(err.stack).includes(token));
      return true;
    });
  }
  assert.equal(console.log.mock.callCount(), 0);
});

// Followed, a redirect of the POST could end in a GET that answers 200, which is no dispatch.
test("a redirect is an error and is not followed", async (t) => {
  const log = t.mock.method(console, "log", () => {});
  const seen = [];
  const server = createServer((req, res) => {
    seen.push(`${req.method} ${req.url}`);
    if (req.url === "/moved") return res.end("ok");
    res.writeHead(302, { Location: "/moved" }).end();
  });
  await new Promise((done) => server.listen(0, "127.0.0.1", done));
  t.after(() => server.close());
  const local = (url, init) => fetch(`http://127.0.0.1:${server.address().port}/dispatches`, init);
  await assert.rejects(dispatch(env, local), /HTTP 302 /);
  assert.deepEqual(seen, ["POST /dispatches"]);
  assert.equal(log.mock.callCount(), 0);
});

test("a request that cannot be sent is an error, without the token", async () => {
  const send = async () => {
    throw new TypeError(`"Bearer ${token}" is an invalid header value`);
  };
  await assert.rejects(dispatch(env, send), (err) => {
    assert.match(err.message, /was not sent: .*invalid header value/);
    assert.ok(!String(err.stack).includes(token));
    assert.equal(err.cause, undefined);
    return true;
  });
});

test("without the secret nothing is sent", async () => {
  for (const GITHUB_TOKEN of [undefined, "", " \n"]) {
    const send = answering(204);
    await assert.rejects(dispatch({ ...vars, GITHUB_TOKEN }, send), /GITHUB_TOKEN is not set/);
    assert.equal(send.mock.callCount(), 0);
  }
});

test("the cron event dispatches, and fails when the dispatch does", async (t) => {
  t.mock.method(console, "log", () => {});
  const send = t.mock.method(globalThis, "fetch", async () => new Response(null, { status: 204 }));
  await worker.scheduled({}, env);
  assert.equal(send.mock.callCount(), 1);
  send.mock.mockImplementation(async () => new Response("Bad credentials", { status: 401 }));
  await assert.rejects(worker.scheduled({}, env), /HTTP 401/);
});

test("a request to the Worker is answered 404 and starts nothing", async (t) => {
  const send = t.mock.method(globalThis, "fetch", async () => new Response());
  const res = await worker.fetch(new Request("https://scheduler.example/"), env);
  assert.equal(res.status, 404);
  assert.equal(send.mock.callCount(), 0);
});

test("the Worker is started by the cron alone", () => {
  assert.match(config, /^\[triggers\]\ncrons = \["17 3 \* \* \*"\]$/m);
  assert.match(config, /^workers_dev = false$/m);
  assert.doesNotMatch(config, /^\s*(routes?\b|\[\[routes\]\])/m);
});
