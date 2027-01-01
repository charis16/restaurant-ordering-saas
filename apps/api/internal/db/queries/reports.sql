-- Merchant sales reporting (Phase 5G).
--
-- Every query here is scoped by the caller's tenant AND the set of outlets the
-- caller is authorized for, so an outlet-scoped user can never read another
-- outlet's numbers (ADR-028). The reporting window is half-open on the parent
-- order's created_at (`>= from`, `< to`), so a boundary instant is counted
-- exactly once and the boundary is defined in one place. `sqlc.slice` binds the
-- authorized outlet ids as a uuid[] parameter.

-- SalesReportTotals aggregates the customer-transaction metrics over parent
-- orders that are wholly within the caller's authorized outlets: a parent is
-- counted only when every one of its sub-orders belongs to the caller's tenant
-- and to an authorized outlet. A parent whose sub-orders span another tenant or
-- an unauthorized outlet is EXCLUDED here, because summing its total would
-- expose another tenant's amount (ADR-025 #6, ADR-028); that parent still
-- contributes the caller's own sub-order sales in SalesReportByOutlet. Each
-- counted parent is distinct (never double-counted across several of the
-- caller's outlets) and GOV sums those distinct parent totals. Paid/unpaid come
-- from the parent-level cash collection (ADR-043) and therefore add up to GOV,
-- because no per-restaurant allocation exists yet (ADR-027 Open).
-- name: SalesReportTotals :one
WITH scoped_orders AS (
    SELECT so.order_id
    FROM sub_orders so
    JOIN orders o ON o.id = so.order_id
    WHERE so.tenant_id = sqlc.arg(tenant_id)
      AND so.outlet_id = ANY (sqlc.slice(outlet_ids)::uuid[])
      AND (sqlc.narg(from_time)::timestamptz IS NULL OR o.created_at >= sqlc.narg(from_time)::timestamptz)
      AND (sqlc.narg(to_time)::timestamptz IS NULL OR o.created_at < sqlc.narg(to_time)::timestamptz)
    GROUP BY so.order_id
),
complete_orders AS (
    SELECT o.id, o.total_amount
    FROM orders o
    JOIN sub_orders so ON so.order_id = o.id
    WHERE o.id IN (SELECT order_id FROM scoped_orders)
    GROUP BY o.id, o.total_amount
    HAVING COUNT(*) = COUNT(*) FILTER (
        WHERE so.tenant_id = sqlc.arg(tenant_id)
          AND so.outlet_id = ANY (sqlc.slice(outlet_ids)::uuid[])
    )
)
SELECT
    (SELECT COUNT(*) FROM complete_orders)::bigint AS order_count,
    COALESCE((SELECT SUM(total_amount) FROM complete_orders), 0)::bigint AS gov,
    COALESCE((
        SELECT SUM(p.amount) FROM payments p
        JOIN complete_orders c ON c.id = p.order_id
        WHERE p.status = 'PAID'
    ), 0)::bigint AS paid_amount,
    COALESCE((
        SELECT SUM(p.amount) FROM payments p
        JOIN complete_orders c ON c.id = p.order_id
        WHERE p.status = 'UNPAID'
    ), 0)::bigint AS unpaid_amount;

-- SalesReportByOutlet returns each in-scope outlet that had activity, with its
-- own sub-order sales (sub_orders.subtotal_amount), its sub-order count and the
-- distinct parent orders that touched it. Sub-order sales are the restaurant's
-- own figure; the parent order total is never summed here (ADR-026).
-- name: SalesReportByOutlet :many
SELECT
    so.outlet_id,
    COUNT(*)::bigint AS sub_order_count,
    COUNT(DISTINCT so.order_id)::bigint AS order_count,
    COALESCE(SUM(so.subtotal_amount), 0)::bigint AS sales_amount
FROM sub_orders so
JOIN orders o ON o.id = so.order_id
WHERE so.tenant_id = sqlc.arg(tenant_id)
  AND so.outlet_id = ANY (sqlc.slice(outlet_ids)::uuid[])
  AND (sqlc.narg(from_time)::timestamptz IS NULL OR o.created_at >= sqlc.narg(from_time)::timestamptz)
  AND (sqlc.narg(to_time)::timestamptz IS NULL OR o.created_at < sqlc.narg(to_time)::timestamptz)
GROUP BY so.outlet_id;

-- SalesReportByStatus returns the restaurant fulfillment breakdown: how many of
-- the caller's sub-orders are in each lifecycle status (ADR-026/ADR-040).
-- name: SalesReportByStatus :many
SELECT so.status, COUNT(*)::bigint AS count
FROM sub_orders so
JOIN orders o ON o.id = so.order_id
WHERE so.tenant_id = sqlc.arg(tenant_id)
  AND so.outlet_id = ANY (sqlc.slice(outlet_ids)::uuid[])
  AND (sqlc.narg(from_time)::timestamptz IS NULL OR o.created_at >= sqlc.narg(from_time)::timestamptz)
  AND (sqlc.narg(to_time)::timestamptz IS NULL OR o.created_at < sqlc.narg(to_time)::timestamptz)
GROUP BY so.status;

-- Reports overview (Phase 9). The merchant Overview screen reads a chart, two
-- activity panels and two rankings, so it cannot reuse the three sales-report
-- aggregates as they are. These queries therefore add the breakdowns the
-- overview shows — per day, per hour, per payment method, per item — while
-- reusing SalesReportTotals/SalesReportByStatus for the headline figures and the
-- fulfillment breakdown.
--
-- Every one of them inherits the sales-report scoping: the caller's tenant, the
-- outlets the caller is authorized for, and the same half-open window on the
-- parent order's created_at. Daily and hourly count parent orders through the
-- same "wholly within the caller's outlets" rule as SalesReportTotals, so a
-- parent shared with another tenant is never counted or summed here either
-- (ADR-025 #6, ADR-028).
--
-- `zone` is the outlet's IANA timezone: a restaurant's business day and its
-- rush hours are local, so bucketing in UTC would put a 20:00 Jakarta order on
-- the next day's bar chart. Postgres resolves the zone (the API only ever
-- passes a value the outlets module already validated).

-- ReportsOverviewDaily is one row per local calendar day that had orders, with
-- the distinct parent orders created that day and their summed totals.
-- name: ReportsOverviewDaily :many
WITH scoped_orders AS (
    SELECT so.order_id
    FROM sub_orders so
    JOIN orders o ON o.id = so.order_id
    WHERE so.tenant_id = sqlc.arg(tenant_id)
      AND so.outlet_id = ANY (sqlc.slice(outlet_ids)::uuid[])
      AND (sqlc.narg(from_time)::timestamptz IS NULL OR o.created_at >= sqlc.narg(from_time)::timestamptz)
      AND (sqlc.narg(to_time)::timestamptz IS NULL OR o.created_at < sqlc.narg(to_time)::timestamptz)
    GROUP BY so.order_id
),
complete_orders AS (
    SELECT o.id, o.total_amount, o.created_at
    FROM orders o
    JOIN sub_orders so ON so.order_id = o.id
    WHERE o.id IN (SELECT order_id FROM scoped_orders)
    GROUP BY o.id, o.total_amount, o.created_at
    HAVING COUNT(*) = COUNT(*) FILTER (
        WHERE so.tenant_id = sqlc.arg(tenant_id)
          AND so.outlet_id = ANY (sqlc.slice(outlet_ids)::uuid[])
    )
)
SELECT
    to_char(complete_orders.created_at AT TIME ZONE sqlc.arg(zone)::text, 'YYYY-MM-DD') AS day,
    COUNT(*)::bigint AS order_count,
    COALESCE(SUM(complete_orders.total_amount), 0)::bigint AS gross_order_value
FROM complete_orders
GROUP BY day
ORDER BY day;

-- ReportsOverviewHourly is one row per local day and hour that had orders, with
-- the distinct parent orders created in it and their summed totals. The date is
-- carried alongside the hour because the overview reads the rush two ways:
-- summed per hour across the period for its session panel, and for one day
-- alone beside the chart. Only non-empty buckets are returned.
-- name: ReportsOverviewHourly :many
WITH scoped_orders AS (
    SELECT so.order_id
    FROM sub_orders so
    JOIN orders o ON o.id = so.order_id
    WHERE so.tenant_id = sqlc.arg(tenant_id)
      AND so.outlet_id = ANY (sqlc.slice(outlet_ids)::uuid[])
      AND (sqlc.narg(from_time)::timestamptz IS NULL OR o.created_at >= sqlc.narg(from_time)::timestamptz)
      AND (sqlc.narg(to_time)::timestamptz IS NULL OR o.created_at < sqlc.narg(to_time)::timestamptz)
    GROUP BY so.order_id
),
complete_orders AS (
    SELECT o.id, o.created_at, o.total_amount
    FROM orders o
    JOIN sub_orders so ON so.order_id = o.id
    WHERE o.id IN (SELECT order_id FROM scoped_orders)
    GROUP BY o.id, o.created_at, o.total_amount
    HAVING COUNT(*) = COUNT(*) FILTER (
        WHERE so.tenant_id = sqlc.arg(tenant_id)
          AND so.outlet_id = ANY (sqlc.slice(outlet_ids)::uuid[])
    )
)
SELECT
    to_char(complete_orders.created_at AT TIME ZONE sqlc.arg(zone)::text, 'YYYY-MM-DD') AS day,
    (EXTRACT(HOUR FROM complete_orders.created_at AT TIME ZONE sqlc.arg(zone)::text))::int AS hour,
    COUNT(*)::bigint AS order_count,
    COALESCE(SUM(complete_orders.total_amount), 0)::bigint AS gross_order_value
FROM complete_orders
GROUP BY day, hour
ORDER BY day, hour;

-- ReportsOverviewPaymentMethods splits the collected money by how it was
-- collected. Only PAID records count — the same rule SalesReportTotals uses for
-- its paid figure — so the amounts here add up to that figure exactly. `count`
-- is the number of paid payment records of that method, which is one per order
-- unless a group split its bill across methods (ADR-043).
-- name: ReportsOverviewPaymentMethods :many
WITH scoped_orders AS (
    SELECT so.order_id
    FROM sub_orders so
    JOIN orders o ON o.id = so.order_id
    WHERE so.tenant_id = sqlc.arg(tenant_id)
      AND so.outlet_id = ANY (sqlc.slice(outlet_ids)::uuid[])
      AND (sqlc.narg(from_time)::timestamptz IS NULL OR o.created_at >= sqlc.narg(from_time)::timestamptz)
      AND (sqlc.narg(to_time)::timestamptz IS NULL OR o.created_at < sqlc.narg(to_time)::timestamptz)
    GROUP BY so.order_id
),
complete_orders AS (
    SELECT o.id
    FROM orders o
    JOIN sub_orders so ON so.order_id = o.id
    WHERE o.id IN (SELECT order_id FROM scoped_orders)
    GROUP BY o.id
    HAVING COUNT(*) = COUNT(*) FILTER (
        WHERE so.tenant_id = sqlc.arg(tenant_id)
          AND so.outlet_id = ANY (sqlc.slice(outlet_ids)::uuid[])
    )
)
SELECT
    p.method,
    COUNT(*)::bigint AS count,
    COALESCE(SUM(p.amount), 0)::bigint AS amount
FROM payments p
JOIN complete_orders c ON c.id = p.order_id
WHERE p.status = 'PAID'
GROUP BY p.method
ORDER BY amount DESC, p.method;

-- ReportsOverviewTopItems ranks the caller's own sold lines by quantity. It
-- groups by the name snapshot rather than menu_item_id, because the snapshot is
-- what the guest actually bought and survives a renamed or deleted menu item
-- (menu_item_id is also nullable for counter orders). Scoped on the caller's
-- own order_items, so a parent shared with another tenant contributes only the
-- caller's lines — the same rule SalesReportByOutlet applies to sub-order sales
-- (ADR-026).
-- name: ReportsOverviewTopItems :many
SELECT
    oi.item_name_snapshot AS name,
    SUM(oi.quantity)::bigint AS quantity,
    COALESCE(SUM(oi.line_total_amount), 0)::bigint AS amount
FROM order_items oi
JOIN sub_orders so ON so.id = oi.sub_order_id
JOIN orders o ON o.id = so.order_id
WHERE oi.tenant_id = sqlc.arg(tenant_id)
  AND oi.outlet_id = ANY (sqlc.slice(outlet_ids)::uuid[])
  AND (sqlc.narg(from_time)::timestamptz IS NULL OR o.created_at >= sqlc.narg(from_time)::timestamptz)
  AND (sqlc.narg(to_time)::timestamptz IS NULL OR o.created_at < sqlc.narg(to_time)::timestamptz)
GROUP BY oi.item_name_snapshot
ORDER BY quantity DESC, amount DESC, name
LIMIT sqlc.arg(item_limit);
