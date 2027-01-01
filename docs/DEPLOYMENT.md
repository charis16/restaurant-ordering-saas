# Deployment & Operations

**Baseline:** Docker Compose on a VPS, reverse proxy with Nginx.  
**Status:** Proposed; host/provider details are deployment-specific.

## 1. Environments

- `local`: developer machine.
- `staging`: test environment with sandbox payment provider.
- `production`: live merchant environment.

Never use production secrets or real customer data in local development.

## 2. Services

MVP services:
- `web`: Next.js application.
- `api`: Go service (compiled binary).
- `db`: PostgreSQL.
- `nginx`: reverse proxy.

Optional later:
- Redis (only if queue/cache/rate-limit architecture needs it).
- Worker process (only when asynchronous workload requires it).

## 3. Environment variables

Document exact variable names in `.env.example`, with placeholders only:
- `NODE_ENV` (Next.js web)
- `APP_ENV` (Go API)
- `WEB_URL`
- `API_URL`
- `DATABASE_URL`
- `AUTH_SECRET` or session secret
- `R2_ACCOUNT_ID`
- `R2_ACCESS_KEY_ID`
- `R2_SECRET_ACCESS_KEY`
- `R2_BUCKET`
- `R2_PUBLIC_BASE_URL` (if public delivery is configured)
- `PAYMENT_PROVIDER`
- Provider server credentials and webhook secret
- `MIDTRANS_ENV` (`sandbox` | `production`) and `MIDTRANS_SERVER_KEY` / `MIDTRANS_SIGNATURE_SECRET` (ADR-047; server-only, never `NEXT_PUBLIC_*`)
- `SENTRY_DSN` (optional)

Do not commit `.env`.

**Local loading:** the API reads only its own process environment — the binary has no `.env` loader (existing convention). For local development the project-root `.env` is consumed by Docker Compose variable substitution (see `.env.example`); running the API directly (for example `go run ./cmd/server`) requires the variables to be exported in the shell. Midtrans values are optional: an empty `MIDTRANS_SERVER_KEY` keeps online payments unavailable while the API still boots, and `MIDTRANS_ENV` must match the server key prefix (`SB-Mid-server-` for sandbox, `Mid-server-` for production) or startup fails.

## 4. Docker requirements

- Pin stable image versions; avoid `latest` in production.
- Build the Go API with a multi-stage Dockerfile (build stage → minimal runtime image containing only the compiled static binary).
- Build the Next.js app with `output: "standalone"` and ship only the standalone server output, static assets, and `public/` in a non-root runtime stage.
- Ship schema migrations as a dedicated image target (`migrate`) built from the same source revision as the API image, so the applied schema always matches the deployed binary.
- Run as non-root where feasible.
- Add health checks. Probe `127.0.0.1`, not `localhost`: the standalone Next.js server binds IPv4 only and `localhost` may resolve to `::1` first.
- Persist database data using a named volume.
- Do not expose database or application ports publicly in production; only Nginx publishes a port.
- Configure restart policy.
- Use separate networks where practical (an `apps` network for web/api/nginx and an internal `data` network for api/db).
- Keep secrets outside image layers.

## 5. CI/CD

Each application has its own independent pipeline. A change to one application never builds, tests, or deploys the other.

Workflows (`.github/workflows/`):

| Workflow | Trigger | Purpose |
| --- | --- | --- |
| `ci-web.yml` | PR + push to `main` | Web lint, typecheck, format, build, production image build |
| `ci-api.yml` | PR + push to `main` | Go format, vet, test, sqlc drift, migration up/down, build, API + migrations image build |
| `ci-infra.yml` | PR + push to `main` | Compose config validation, Nginx config validation, Dockerfile checks, workflow lint |
| `web-deploy.yml` | Tag `web-v*` or manual dispatch | Build and push the web image, then deploy web only |
| `api-deploy.yml` | Tag `api-v*` or manual dispatch | Build and push API + migrations images, run migrations, deploy API only |

Path filtering:

- `dorny/paths-filter` decides which of `web` / `api` / `shared` / `infra` / `docker` changed.
- `packages/shared/**` changes trigger both web and API CI.
- `apps/web/Dockerfile` triggers web CI plus infrastructure validation, never API CI; `apps/api/Dockerfile` behaves the mirror-wise.
- Documentation-only changes trigger no application build.
- Every CI workflow ends with an always-running gate job (`web-ci-gate`, `api-ci-gate`, `infra-ci-gate`) that succeeds when its checks passed or were skipped. Configure these gate jobs as the required status checks on `main` so a filtered-out run never leaves a PR permanently pending.

Deployment safety:

- `web-deploy.yml` and `api-deploy.yml` are fully independent; a web deploy never restarts the API, and an API deploy never restarts the web app.
- Nginx resolves upstreams per request through Docker's embedded DNS, so application deploys never require an Nginx reload or restart.
- The API deploy runs migrations (via the migrations image, `--no-deps`) **before** rolling out the new API binary.
- Migrations must be backward compatible (expand/contract) so the previous API version keeps working during the rollout window.
- After rollout, each deploy polls the container health status and rolls back to the previously recorded tag if the service does not become healthy.
- Deploys are disabled by default: both deploy workflows are gated on the repository variable `DEPLOY_ENABLED == 'true'`.

## 6. Deployment flow

1. Merge to `main`; CI passes and images are buildable.
2. Tag (`web-v*` or `api-v*`) or dispatch the deploy workflow manually.
3. Build and push immutable images to GHCR.
4. Back up database.
5. On the server: pull images for the target application only.
6. API deploys only — run migrations once, before rollout.
7. Roll out the application container only (`--no-deps`, `--no-build`).
8. Check health endpoints and logs; roll back on failure.
9. Run smoke test: public menu, create test order in staging.
10. Monitor errors.

Do not automatically run destructive migrations without review.

## 7. Reverse proxy and domains

- HTTPS required.
- Route customer/merchant web traffic to web service.
- Route `/api` and webhook paths to API service.
- Set correct proxy headers and request body size.
- Configure webhook path to preserve raw body if provider signature requires it.
- Do not expose internal service ports.

## 8. Backups

- Automated daily database backup as an initial baseline.
- Retain multiple restore points.
- Encrypt backups.
- Store backup separately from VPS.
- Test restore regularly; a backup is not proven until restore is tested.
- Define RPO/RTO before production scale.

## 9. Monitoring

- Health/readiness checks.
- Application error tracking.
- CPU, RAM, disk, database storage.
- HTTP 5xx and latency.
- Payment webhook failures and retries.
- Backup success/failure.
- Alert on disk pressure and repeated service restarts.

## 10. Release checklist

- [ ] Environment variables verified.
- [ ] CI checks green on the merging commit.
- [ ] Migration reviewed and backward compatible with the running version.
- [ ] Database backup completed.
- [ ] Payment mode correct (sandbox/live).
- [ ] Webhook URL and secret correct.
- [ ] HTTPS active.
- [ ] Health checks green.
- [ ] Smoke tests pass.
- [ ] Rollback plan available.
