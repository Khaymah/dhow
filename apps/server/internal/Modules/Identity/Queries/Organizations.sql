-- name: LockOrganizationCreation :exec
SELECT pg_advisory_xact_lock(hashtextextended('dhow.organization-create:' || (@user_id::uuid)::text, 0));

-- name: CountOwnedOrganizations :one
SELECT count(*)::bigint
FROM "Memberships" m
JOIN "Organizations" o ON o."Id" = m."OrganizationId" AND NOT o."IsDeleted"
WHERE m."UserId" = @user_id AND m."Role" = 'owner' AND NOT m."IsDeleted";
