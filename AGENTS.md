# Agent instructions

- Write code, comments, commit messages, issues and pull requests in English.
- Commit subjects take the form `<type>(<scope>): <summary>`. A behaviour change states the root
  cause or reason, the change, and how it was verified.
- `SPEC.md` is the contract. A change to how a fact or tier is computed changes `SPEC.md` in the
  same commit.
- Every overlay domain needs evidence in its entry. Never add a domain that is a public suffix
  (for example `vercel.app`): its subdomains belong to other people.
- Readings use no credentials and make no tool calls. A host gets one reading at a time, a second
  apart, at most 20 per run (the `--per-host` default). One run a day is scheduled, but the limit is
  not per day: manual runs and re-runs add to it (`SPEC.md`, Readings).
- Never commit secrets or tokens. The feed holds only what anyone can read without signing in.
