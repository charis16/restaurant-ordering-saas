-- Typo-tolerant menu search (ADR-048).
--
-- sqlc.arg(query) is the caller-normalized query: lowercased, trimmed,
-- whitespace-collapsed, and length-capped. Every comparison is against
-- lower(column), so the trigram indexes in 000021_menu_search_trgm are usable
-- for the prefix/substring arms below.
--
-- Scoped exactly like ListActiveMenuForLocation: only the outlets assigned
-- (ACTIVE) to one ordering location, only ACTIVE categories and ACTIVE,
-- available items. The location id always comes from the validated QR token, so
-- search can never cross tenants (SECURITY.md §4). sqlc.narg(category_id) is an
-- optional filter; it can only ever narrow the same location-scoped set, so an
-- out-of-scope category simply yields no rows rather than leaking another
-- outlet.
--
-- A row is returned when it matches the query on any searched field by one of
-- three deliberately separate arms (FR-03/FR-04):
--   * partial  -- the term begins a field, or (once it is 3+ characters, so a
--                2-letter fragment cannot pull in half the menu) appears inside
--                one;
--   * typo     -- trigram similarity above sqlc.arg(similarity_threshold)
--                (FR-02); this is the single tunable knob for how loose a match
--                may be. It uses strict_word_similarity, which scores the
--                query against the best-matching word region of the field, so a
--                one-word typo ("gonyeng") is not diluted by the rest of a
--                multi-word name ("nasi goreng kampung"). Like the partial arm
--                it needs 3+ characters: short fragments score noisily (a
--                2-letter "am" lands on "ayam"), so the length gate, not the
--                threshold, is what keeps them out;
--   * synonym  -- the item name carries an accepted alias of what was typed
--                (FR-08), e.g. "nasgor" -> "nasi goreng".
--
-- Ranking is the explicit priority ladder from FR-04: an exact name beats a name
-- prefix, which beats a name substring, and so on through category, restaurant,
-- description, and finally a synonym match; trigram similarity breaks the
-- remaining ties. An exact match on the typed query is rank 0, so it always
-- outranks a synonym match (rank 9). match_rank and similarity_score are
-- selected only so ORDER BY can name them.
-- name: SearchMenuForLocation :many
SELECT
    o.id            AS outlet_id,
    o.name          AS outlet_name,
    mi.id           AS item_id,
    mi.name         AS item_name,
    mi.description  AS item_description,
    mi.price_amount AS item_price_amount,
    mi.image_key    AS item_image_key,
    -- has_options mirrors ListActiveMenuForLocation: picking an item with a live
    -- option must open the configuration sheet (ADR-020).
    (
        EXISTS (
            SELECT 1
            FROM variant_groups vg
            JOIN menu_item_variants v ON v.variant_group_id = vg.id
            WHERE vg.menu_item_id = mi.id AND v.is_active = true
        )
        OR EXISTS (
            SELECT 1
            FROM modifier_groups mg
            JOIN modifiers m ON m.modifier_group_id = mg.id
            WHERE mg.menu_item_id = mi.id AND m.is_active = true
        )
    ) AS item_has_options,
    CASE
        WHEN lower(mi.name) = sqlc.arg(query)                 THEN 0
        WHEN lower(mi.name) LIKE sqlc.arg(query) || '%'       THEN 1
        WHEN lower(mi.name) LIKE '%' || sqlc.arg(query) || '%' THEN 2
        WHEN lower(c.name) = sqlc.arg(query)                  THEN 3
        WHEN lower(c.name) LIKE sqlc.arg(query) || '%'        THEN 4
        WHEN lower(o.name) = sqlc.arg(query)                  THEN 5
        WHEN lower(o.name) LIKE '%' || sqlc.arg(query) || '%' THEN 6
        WHEN lower(c.name) LIKE '%' || sqlc.arg(query) || '%' THEN 7
        WHEN lower(mi.description) LIKE '%' || sqlc.arg(query) || '%' THEN 8
        WHEN lower(mi.name) LIKE ANY (sqlc.arg(synonym_patterns)::text[]) THEN 9
        ELSE 10
    END AS match_rank,
    GREATEST(
        strict_word_similarity(sqlc.arg(query), lower(mi.name)),
        strict_word_similarity(sqlc.arg(query), lower(o.name)),
        strict_word_similarity(sqlc.arg(query), lower(c.name))
    )::float8 AS similarity_score,
    -- The full match count before LIMIT, so the UI can say "showing 20 of 35"
    -- without a second query. A window function is evaluated before LIMIT.
    COUNT(*) OVER () AS total_matches
FROM location_outlets lo
JOIN outlets o ON o.id = lo.outlet_id
JOIN tenants t ON t.id = lo.tenant_id
JOIN categories c
    ON c.outlet_id = o.id AND c.tenant_id = o.tenant_id AND c.is_active = true
JOIN menu_items mi
    ON mi.category_id = c.id AND mi.tenant_id = o.tenant_id
   AND mi.is_active = true AND mi.is_available = true
WHERE lo.location_id = sqlc.arg(location_id)
  AND lo.status = 'ACTIVE'
  AND o.status = 'ACTIVE'
  AND t.status = 'ACTIVE'
  AND (sqlc.narg(category_id)::uuid IS NULL OR c.id = sqlc.narg(category_id)::uuid)
  AND (
        lower(mi.name) LIKE sqlc.arg(query) || '%'
     OR lower(c.name) LIKE sqlc.arg(query) || '%'
     OR lower(o.name) LIKE sqlc.arg(query) || '%'
     OR (char_length(sqlc.arg(query)) >= 3 AND (
              lower(mi.name) LIKE '%' || sqlc.arg(query) || '%'
           OR lower(c.name) LIKE '%' || sqlc.arg(query) || '%'
           OR lower(o.name) LIKE '%' || sqlc.arg(query) || '%'
        ))
     OR (char_length(sqlc.arg(query)) >= 3 AND (
              strict_word_similarity(sqlc.arg(query), lower(mi.name)) >= sqlc.arg(similarity_threshold)::float8
           OR strict_word_similarity(sqlc.arg(query), lower(o.name)) >= sqlc.arg(similarity_threshold)::float8
           OR strict_word_similarity(sqlc.arg(query), lower(c.name)) >= sqlc.arg(similarity_threshold)::float8
           OR strict_word_similarity(sqlc.arg(query), lower(mi.description)) >= sqlc.arg(similarity_threshold)::float8
        ))
     OR lower(mi.name) LIKE ANY (sqlc.arg(synonym_patterns)::text[])
  )
ORDER BY match_rank, similarity_score DESC, mi.name, mi.id
LIMIT sqlc.arg(max_results);

-- SearchMenuForOutlet is SearchMenuForLocation scoped to one outlet instead of
-- a guest's ordering location (ADR-049): the cashier rings up from the outlet
-- they are authorised for, so there is no QR token to derive a scope from and
-- the outlet/tenant pair is the scope the catalog service has already checked.
--
-- The predicate arms and the ranking ladder are deliberately identical to the
-- location query -- only the FROM/WHERE scope differs -- so "nasgor" finds the
-- same dish at the till as it does on the guest menu, and the ladder documented
-- in API.md describes both. sqlc.embed is used so a result carries the
-- menu-item row itself -- the same shape the catalog list returns, mapped by the
-- same helper -- rather than the flattened columns a `mi.*` would produce.
-- name: SearchMenuForOutlet :many
SELECT
    sqlc.embed(mi),
    CASE
        WHEN lower(mi.name) = sqlc.arg(query)                 THEN 0
        WHEN lower(mi.name) LIKE sqlc.arg(query) || '%'       THEN 1
        WHEN lower(mi.name) LIKE '%' || sqlc.arg(query) || '%' THEN 2
        WHEN lower(c.name) = sqlc.arg(query)                  THEN 3
        WHEN lower(c.name) LIKE sqlc.arg(query) || '%'        THEN 4
        WHEN lower(o.name) = sqlc.arg(query)                  THEN 5
        WHEN lower(o.name) LIKE '%' || sqlc.arg(query) || '%' THEN 6
        WHEN lower(c.name) LIKE '%' || sqlc.arg(query) || '%' THEN 7
        WHEN lower(mi.description) LIKE '%' || sqlc.arg(query) || '%' THEN 8
        WHEN lower(mi.name) LIKE ANY (sqlc.arg(synonym_patterns)::text[]) THEN 9
        ELSE 10
    END AS match_rank,
    GREATEST(
        strict_word_similarity(sqlc.arg(query), lower(mi.name)),
        strict_word_similarity(sqlc.arg(query), lower(o.name)),
        strict_word_similarity(sqlc.arg(query), lower(c.name))
    )::float8 AS similarity_score,
    COUNT(*) OVER () AS total_matches
FROM menu_items mi
JOIN categories c
    ON c.id = mi.category_id AND c.tenant_id = mi.tenant_id
JOIN outlets o
    ON o.id = mi.outlet_id AND o.tenant_id = mi.tenant_id
WHERE mi.tenant_id = sqlc.arg(tenant_id)
  AND mi.outlet_id = sqlc.arg(outlet_id)
  AND mi.is_active = true
  AND c.is_active = true
  AND (sqlc.narg(category_id)::uuid IS NULL OR c.id = sqlc.narg(category_id)::uuid)
  AND (
        lower(mi.name) LIKE sqlc.arg(query) || '%'
     OR lower(c.name) LIKE sqlc.arg(query) || '%'
     OR lower(o.name) LIKE sqlc.arg(query) || '%'
     OR (char_length(sqlc.arg(query)) >= 3 AND (
              lower(mi.name) LIKE '%' || sqlc.arg(query) || '%'
           OR lower(c.name) LIKE '%' || sqlc.arg(query) || '%'
           OR lower(o.name) LIKE '%' || sqlc.arg(query) || '%'
        ))
     OR (char_length(sqlc.arg(query)) >= 3 AND (
              strict_word_similarity(sqlc.arg(query), lower(mi.name)) >= sqlc.arg(similarity_threshold)::float8
           OR strict_word_similarity(sqlc.arg(query), lower(o.name)) >= sqlc.arg(similarity_threshold)::float8
           OR strict_word_similarity(sqlc.arg(query), lower(c.name)) >= sqlc.arg(similarity_threshold)::float8
           OR strict_word_similarity(sqlc.arg(query), lower(mi.description)) >= sqlc.arg(similarity_threshold)::float8
        ))
     OR lower(mi.name) LIKE ANY (sqlc.arg(synonym_patterns)::text[])
  )
ORDER BY match_rank, similarity_score DESC, mi.name, mi.id
LIMIT sqlc.arg(max_results);
