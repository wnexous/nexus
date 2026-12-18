-- name: ListMapPlaces :many
SELECT item, x, z FROM map_places ORDER BY item;

-- name: SetMapPlace :exec
INSERT INTO map_places (item, x, z) VALUES (@item, @x, @z)
ON CONFLICT (item) DO UPDATE SET x = excluded.x, z = excluded.z, updated_at = now();

-- name: ForgetMapPlace :exec
DELETE FROM map_places WHERE item = @item;

-- name: ForgetMapPlaces :exec
DELETE FROM map_places;
