// Starts the daily run on time (#127). GitHub may start a `schedule` event hours late or drop it, so
// a Cloudflare Cron Trigger dispatches .github/workflows/readings.yml instead; the workflow's own
// schedule is only the fallback. This Worker does nothing else, and is deployed by hand
// (README, Deploying). What it dispatches is set in wrangler.toml.

export function dispatchRequest(env) {
  const token = (env.GITHUB_TOKEN ?? "").trim();
  if (!token) throw new Error("GITHUB_TOKEN is not set (README, Deploying)");
  return {
    url: `https://api.github.com/repos/${env.GITHUB_REPOSITORY}/actions/workflows/${env.GITHUB_WORKFLOW}/dispatches`,
    init: {
      method: "POST",
      // A redirect is not followed: it would turn into a GET whose 200 passes for a dispatch.
      redirect: "manual",
      headers: {
        Authorization: `Bearer ${token}`,
        Accept: "application/vnd.github+json",
        "X-GitHub-Api-Version": "2022-11-28",
        // GitHub refuses a request without one.
        "User-Agent": "mcporigin-scheduler (+https://mcporigin.dev)",
        "Content-Type": "application/json",
      },
      body: JSON.stringify({ ref: env.GITHUB_REF, inputs: { trigger: "cron" } }),
    },
  };
}

// A failure throws, so the cron event is recorded as an error. What is thrown never holds the token:
// the error of a refused header value quotes the value.
export async function dispatch(env, send = fetch) {
  const { url, init } = dispatchRequest(env);
  const clean = (s) => String(s).replaceAll(env.GITHUB_TOKEN.trim(), "[token]").slice(0, 500);
  const target = `${env.GITHUB_WORKFLOW}@${env.GITHUB_REF}`;
  let res;
  try {
    res = await send(url, { ...init, signal: AbortSignal.timeout(30_000) });
  } catch (err) {
    throw new Error(`dispatch of ${target} was not sent: ${clean(err)}`);
  }
  if (!res.ok) {
    const answer = await res.text().catch(() => "");
    throw new Error(`dispatch of ${target} failed: HTTP ${res.status} ${clean(answer)}`);
  }
  console.log(`dispatched ${target}: HTTP ${res.status}`);
}

export default {
  async scheduled(controller, env) {
    await dispatch(env);
  },
  // There is no route and no workers.dev address; should one be added, it starts nothing.
  fetch() {
    return new Response("Not found\n", { status: 404 });
  },
};
