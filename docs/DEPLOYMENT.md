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
- `SENTRY_DSN` (optional)

Do not commit `.env`.

## 4. Docker requirements

- Pin stable image versions; avoid `latest` in production.
- Build the Go API with a multi-stage Dockerfile (build stage → minimal runtime image containing only the compiled static binary).
- Run as non-root where feasible.
- Add health checks.
- Persist database data using a named volume.
- Do not expose database port publicly.
- Configure restart policy.
- Use separate networks where practical.
- Keep secrets outside image layers.

## 5. Deployment flow

1. Build and test.
2. Build immutable images.
3. Back up database.
4. Pull images on server.
5. Run migration command once.
6. Restart services.
7. Check health endpoints and logs.
8. Run smoke test: login, public menu, create test order in staging.
9. Monitor errors.

Do not automatically run destructive migrations without review.

## 6. Reverse proxy and domains

- HTTPS required.
- Route customer/merchant web traffic to web service.
- Route `/api` and webhook paths to API service.
- Set correct proxy headers and request body size.
- Configure webhook path to preserve raw body if provider signature requires it.
- Do not expose internal service ports.

## 7. Backups

- Automated daily database backup as an initial baseline.
- Retain multiple restore points.
- Encrypt backups.
- Store backup separately from VPS.
- Test restore regularly; a backup is not proven until restore is tested.
- Define RPO/RTO before production scale.

## 8. Monitoring

- Health/readiness checks.
- Application error tracking.
- CPU, RAM, disk, database storage.
- HTTP 5xx and latency.
- Payment webhook failures and retries.
- Backup success/failure.
- Alert on disk pressure and repeated service restarts.

## 9. Release checklist

- [ ] Environment variables verified.
- [ ] Database backup completed.
- [ ] Migration reviewed.
- [ ] Payment mode correct (sandbox/live).
- [ ] Webhook URL and secret correct.
- [ ] HTTPS active.
- [ ] Health checks green.
- [ ] Smoke tests pass.
- [ ] Rollback plan available.
