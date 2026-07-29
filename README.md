# Multi-Provider LLM Gateway

**Status:** Planned (build order #3)
**Stack:** Go

## Problem
Applications calling LLM providers directly are locked to one vendor, have no cost visibility, and break entirely when a provider has an outage.

## Planned deliverables
- Provider-agnostic routing (Anthropic/OpenAI/etc.) with automatic fallback
- Response caching for repeated prompts
- Per-tenant cost tracking
- `scripts/simulate.sh` — end-to-end script driving realistic prompt traffic, including a forced-provider-failure scenario to prove fallback works
- Architecture diagram + tradeoffs section in README (why a gateway vs SDK-per-service)
