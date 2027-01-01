-- Web Push subscriptions (ADR-045).
--
-- A subscription is scoped to one audience (MERCHANT by tenant, or CUSTOMER by
-- order) and delivery is resolved by that scope only, so a merchant device can
-- never receive another tenant's order and a customer device only ever receives
-- the order it subscribed for. The queries here take the audience's own key
-- (tenant id or order id) and never a raw push endpoint from a request body on
-- the read path.

-- UpsertPushSubscription stores or refreshes a device subscription. The
-- endpoint is the natural key: a re-subscribe updates the keys and scope in
-- place rather than duplicating the device.
-- name: UpsertPushSubscription :one
INSERT INTO push_subscriptions (endpoint, p256dh, auth, scope, user_id, tenant_id, order_id)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (endpoint) DO UPDATE
SET p256dh = EXCLUDED.p256dh,
    auth = EXCLUDED.auth,
    scope = EXCLUDED.scope,
    user_id = EXCLUDED.user_id,
    tenant_id = EXCLUDED.tenant_id,
    order_id = EXCLUDED.order_id,
    updated_at = now()
RETURNING *;

-- DeletePushSubscriptionByEndpoint removes a device subscription the user (or
-- the device itself) has opted out of. It is scoped by endpoint, which is
-- unique, so it can only ever delete the caller's own device.
-- name: DeletePushSubscriptionByEndpoint :exec
DELETE FROM push_subscriptions WHERE endpoint = $1;

-- DeletePushSubscriptionByID drops a subscription the push service reported as
-- expired (HTTP 404/410), so delivery stops retrying a dead endpoint.
-- name: DeletePushSubscriptionByID :exec
DELETE FROM push_subscriptions WHERE id = $1;

-- ListMerchantPushSubscriptions returns every merchant device subscribed for a
-- tenant; a new order fans out to all of them.
-- name: ListMerchantPushSubscriptions :many
SELECT * FROM push_subscriptions
WHERE scope = 'MERCHANT' AND tenant_id = $1;

-- ListCustomerPushSubscriptionsForOrder returns every device tracking one
-- parent order; a status change fans out to all of them.
-- name: ListCustomerPushSubscriptionsForOrder :many
SELECT * FROM push_subscriptions
WHERE scope = 'CUSTOMER' AND order_id = $1;
