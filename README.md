# Multi-Provider LLM Gateway

A Go gateway that sits in front of multiple LLM providers: provider-agnostic routing with automatic fallback, response caching, and per-tenant cost tracking. Built to prove I understand the operational problems of depending on an LLM API in production, not just that I can call one.

## A note on how this is tested, upfront

This gateway has genuine, working adapters for Anthropic and OpenAI (`internal/provider/anthropic`, `internal/provider/openai`), each built as a real HTTP client against that provider's actual API contract. But the default demo, the unit tests, and CI never call the real Anthropic or OpenAI APIs. That would need a real API key checked in or provided as a secret, and would cost real money every time someone runs the tests or CI runs on a push.

Instead:

- The two real provider adapters are unit tested against a local `httptest.Server` that replicates each provider's actual response shape (correct headers, correct request body, correct response parsing). That proves the adapters are built correctly without spending anything or needing a key.
- The end-to-end demo (`docker-compose` plus `scripts/simulate.sh`) runs against `cmd/mockprovider`, a small HTTP service that simulates a provider, at zero cost, with an HTTP-toggleable chaos mode so the simulation can force a real failure and prove fallback actually works. This is the same pattern `cmd/upstream` uses in [[api-gateway-circuit-breaker]].
- `llmgateway.config.real-example.json` shows how to point the gateway at the real Anthropic and OpenAI adapters instead, reading API keys from environment variables, for anyone who wants to actually run it against a live provider.

## The problem

An application calling an LLM provider's API directly has three problems that only show up once it's actually running in production:

1. **Vendor lock-in.** Every call is hardcoded to one provider's request and response format. Switching providers, or adding a second one, means changing every call site.
2. **No cost visibility.** Token usage and spend are whatever the provider's dashboard says, not something the application itself can see per customer or per feature.
3. **A provider outage takes the application down with it.** If the one provider being called has an incident, every feature depending on it stops working, even though a second provider might be completely fine.

## What I built

A gateway with a single `POST /v1/complete` endpoint that:

- Routes the request through a priority-ordered list of providers (`internal/router`), falling back to the next one immediately if one fails.
- Checks an in-memory cache (`internal/cache`) first, so an identical prompt doesn't cost another provider call.
- Records token usage and an estimated cost per tenant per provider (`internal/cost`), retrievable via `GET /usage/{tenant}`.
- Exposes Prometheus metrics for requests, latency, and estimated spend.

Every provider, real or mock, implements the same `provider.Provider` interface, so the router, cache, and cost tracker never need to know which one they're actually talking to.

## Why I made each choice the way I did

**A separate `cmd/mockprovider` HTTP service instead of an in-process fake.** I could have made a fake `provider.Provider` implementation that just returns canned Go values with no network call at all. I built it as an actual small HTTP service instead, the same way `cmd/upstream` works in the gateway project, because the whole point of the end-to-end simulation is to prove the gateway behaves correctly over a real network call, including a real failure. An in-process fake can't be told "start failing" from an external chaos-toggle request the way a real running service can.

**Fallback with a per-provider cooldown, not a full circuit breaker.** After a provider fails, it's skipped for a short window rather than retried on every request, but there's no failure-count threshold and no half-open trial state like the breaker in [[api-gateway-circuit-breaker]] has. I chose the simpler version here because LLM providers tend to fail in ways that last (an outage, a rate limit), not flap request to request, so the extra state a full breaker tracks wouldn't actually change the routing decisions this project makes. If every provider is in cooldown at once, the router tries all of them anyway rather than failing outright: a possibly-still-broken provider beats returning nothing.

**An in-memory cache instead of the Redis-backed one from [[cache-aside-catalog]].** The interesting part of caching here is that a cache hit on an LLM response directly avoids a real, metered cost, not the caching mechanism itself. An in-process cache is enough to prove that. The honest limitation: if this gateway ran as multiple replicas, a cache hit on one replica wouldn't help the others, the same trade-off already documented for the rate limiter in the gateway project.

**A hardcoded, comment-flagged pricing table instead of a live pricing lookup.** `internal/cost` estimates spend from a static table of per-token prices. Provider pricing changes over time and isn't something this project should be responsible for tracking live, so the table is explicitly commented as a snapshot, not a source of truth for a real invoice.

**Tenant identification via a required header, not the JWT auth from the gateway project.** Every request must carry `X-Tenant-ID` so usage can be attributed correctly, but there's no authentication verifying that header is trustworthy. I left that out deliberately: [[api-gateway-circuit-breaker]] already proves I can build JWT auth, and a real deployment of this gateway would sit behind something like it rather than reimplementing the same auth layer a second time in a different project.

**JSON config with API keys read from environment variables, never from the config file.** Same reasoning as the gateway project's config format (no extra dependency, plenty readable for this shape of data), plus one more constraint specific to this project: a committed config file should never be able to leak a provider API key, so keys are always read from the environment at startup instead.

## Architecture

```mermaid
flowchart TD
    Client -->|POST /v1/complete, X-Tenant-ID| Handler
    Handler -->|cache hit?| Cache[(In-memory cache)]
    Cache -->|hit| Handler
    Handler -->|miss| Router
    Router -->|try in priority order, skip recent failures| P1[Provider 1]
    Router --> P2[Provider 2]
    Handler -.->|record tokens + estimated cost| CostTracker[(Cost tracker)]
    Handler -->|GET /usage/tenant| CostTracker
```

## Endpoints

| Method | Path | Behavior |
|---|---|---|
| `POST` | `/v1/complete` | Runs a completion through the cache and router, requires `X-Tenant-ID` |
| `GET` | `/usage/{tenant}` | Per-provider token usage and estimated cost for that tenant |
| `GET` | `/healthz` | Liveness check |
| `GET` | `/metrics` | Prometheus metrics |

`cmd/mockprovider` also exposes `POST /chaos/fail` and `POST /chaos/recover` to toggle simulated outages, used by the simulation.

## Running it

```bash
make up         # docker compose up -d --build (gateway + mock-a + mock-b)
make simulate    # runs the end-to-end simulation against the running stack
make down        # tears everything down
```

Without Docker, the same stack runs as plain OS processes using `llmgateway.config.local.json`:

```bash
NAME=mock-a PORT=9101 go run ./cmd/mockprovider &
NAME=mock-b PORT=9102 go run ./cmd/mockprovider &
CONFIG_PATH=llmgateway.config.local.json go run ./cmd/gateway &
go run ./cmd/simulate
```

`cmd/simulate` runs eight phases against the real, running stack over HTTP:

1. Waits for the gateway to become healthy.
2. Sends a prompt and confirms it's a cache miss served by the first-priority provider.
3. Sends the identical prompt again and confirms it's served from cache, with no new usage recorded for that provider.
4. Sends a different prompt and confirms it's a fresh cache miss.
5. Forces `mock-a` to fail and confirms the gateway falls back to `mock-b`.
6. Sends another request and confirms `mock-a` stays skipped during its cooldown window.
7. Recovers `mock-a`, waits for the cooldown to elapse, and confirms it's back in rotation as the first-priority provider.
8. Confirms usage was tracked per provider and that mock providers (absent from the pricing table) are correctly treated as free.

## Testing

`make test` runs the full unit test suite, 25 tests, with no external dependencies and no real provider calls:

- **`internal/provider/anthropic`** and **`internal/provider/openai`** (3 tests each): correct request headers and body, correct response parsing, request-level model override, and non-200 status handling, all against a local fake server replicating each API's contract.
- **`internal/provider/mock`** (2 tests): parses a real mockprovider response correctly, handles a non-200 status.
- **`internal/router`** (6 tests): uses the first healthy provider, falls back on failure, errors when everything fails, skips a provider during its cooldown, retries it after the cooldown elapses, and tries every provider anyway when all of them are mid-cooldown.
- **`internal/cache`** (3 tests): identical requests hash to the same key, different content hashes differently, and entries expire correctly by TTL.
- **`internal/cost`** (4 tests): correct cost math for a priced provider, unpriced providers are free, usage accumulates correctly per tenant per provider, and an unknown tenant returns an empty snapshot.
- **`internal/gateway`** (5 tests): missing tenant header rejected, empty messages rejected, a successful request is tracked in usage, an identical second request is a cache hit that doesn't call the provider again, and every provider failing returns a 502.

## CI

`.github/workflows/ci.yml`: `build-test` (build, vet, race-detector tests), `docker-build` (both Dockerfiles), and `e2e`, which runs the real `docker compose` stack and `scripts/simulate.sh` on GitHub's runners, verified locally against the actual compiled binaries (without Docker) before this was ever committed.

## Known limitations (things I'd change for a real production system)

- The cache and cost tracker are both in-memory and per-instance, not shared across replicas. Explained above, under "an in-memory cache."
- The pricing table is a hardcoded snapshot that will drift out of date. Explained above, under "a hardcoded, comment-flagged pricing table."
- Fallback uses a simple cooldown, not a full circuit breaker with a failure threshold or half-open trial state. Explained above, under "fallback with a per-provider cooldown."
- There's no authentication on the gateway's own endpoint, only tenant identification. Explained above, under "tenant identification via a required header."
- The real Anthropic and OpenAI adapters are tested against a faithful fake of each API's contract, but have never been exercised against the live APIs, since doing that from an automated test or CI run would need a real key and cost real money on every run.
- `cmd/mockprovider`'s token counts are a rough word-count approximation, not real tokenization. That's fine for proving the cost-tracking mechanics work, it would not be accurate enough to bill a real customer.
