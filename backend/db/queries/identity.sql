-- name: GetUserByPhone :one
SELECT id, phone, email, full_name, date_of_birth, status, totp_enabled
FROM identity.users WHERE phone = @phone;

-- name: GetStaffByEmail :one
SELECT id, email, password_hash, totp_secret_enc, totp_enabled, full_name, status
FROM identity.users WHERE email = @email;

-- name: GetUserByID :one
SELECT id, phone, email, password_hash, totp_secret_enc, totp_enabled, full_name, date_of_birth, status
FROM identity.users WHERE id = @id;

-- name: CreatePhoneUser :one
INSERT INTO identity.users (phone, full_name, date_of_birth)
VALUES (@phone, @full_name, @date_of_birth)
RETURNING id;

-- name: CreateStaffUser :one
INSERT INTO identity.users (email, password_hash, full_name)
VALUES (@email, @password_hash, @full_name)
RETURNING id;

-- name: SetTOTPSecret :exec
UPDATE identity.users
SET totp_secret_enc = @totp_secret_enc, totp_enabled = false, updated_at = now()
WHERE id = @id;

-- name: EnableTOTP :exec
UPDATE identity.users SET totp_enabled = true, updated_at = now() WHERE id = @id;

-- name: AddRole :exec
INSERT INTO identity.user_roles (user_id, role, scope_id)
VALUES (@user_id, @role, sqlc.narg('scope_id'))
ON CONFLICT DO NOTHING;

-- name: ListRoles :many
SELECT role, scope_id FROM identity.user_roles WHERE user_id = @user_id ORDER BY role;

-- name: InsertRefreshToken :exec
INSERT INTO identity.refresh_tokens (user_id, family_id, token_hash, app, expires_at)
VALUES (@user_id, @family_id, @token_hash, @app, @expires_at);

-- name: GetRefreshTokenForUpdate :one
SELECT id, user_id, family_id, app, expires_at, revoked_at
FROM identity.refresh_tokens WHERE token_hash = @token_hash
FOR UPDATE;

-- name: RevokeRefreshToken :exec
UPDATE identity.refresh_tokens SET revoked_at = now() WHERE id = @id AND revoked_at IS NULL;

-- name: RevokeRefreshFamily :exec
UPDATE identity.refresh_tokens SET revoked_at = now() WHERE family_id = @family_id AND revoked_at IS NULL;

-- name: AdminListUsers :many
-- Newest first. role narrows to holders of that role; q matches name, phone or email.
SELECT u.id, u.full_name, u.phone, u.email, u.status, u.created_at
FROM identity.users u
WHERE (sqlc.narg('role')::text IS NULL
       OR EXISTS (SELECT 1 FROM identity.user_roles r WHERE r.user_id = u.id AND r.role = sqlc.narg('role')))
  AND (sqlc.narg('q')::text IS NULL
       OR u.full_name ILIKE '%' || sqlc.narg('q') || '%'
       OR u.phone LIKE '%' || sqlc.narg('q') || '%'
       OR u.email ILIKE '%' || sqlc.narg('q') || '%')
ORDER BY u.created_at DESC
LIMIT @max_results OFFSET @skip;

-- name: ListRolesForUsers :many
-- Roles for a page of users in one query.
SELECT user_id, role, scope_id FROM identity.user_roles
WHERE user_id = ANY(@user_ids::uuid[])
ORDER BY user_id, role;

-- name: SetUserStatus :execrows
UPDATE identity.users SET status = @status, updated_at = now() WHERE id = @id;

-- name: ListAddresses :many
SELECT * FROM identity.addresses WHERE user_id = $1 ORDER BY is_default DESC, created_at DESC;

-- name: CountAddresses :one
SELECT count(*) FROM identity.addresses WHERE user_id = $1;

-- name: CreateAddress :one
INSERT INTO identity.addresses (user_id, label, label_note, house, area, landmark, lat, lng, is_default)
VALUES (@user_id, @label, @label_note, @house, @area, @landmark, @lat, @lng, @is_default)
RETURNING *;

-- name: UpdateAddress :one
UPDATE identity.addresses
SET label = @label, label_note = @label_note, house = @house, area = @area, landmark = @landmark,
    lat = @lat, lng = @lng, updated_at = now()
WHERE id = @id AND user_id = @user_id
RETURNING *;

-- name: DeleteAddress :one
DELETE FROM identity.addresses WHERE id = $1 AND user_id = $2 RETURNING is_default;

-- name: ClearDefaultAddress :exec
UPDATE identity.addresses SET is_default = false WHERE user_id = $1 AND is_default;

-- name: SetDefaultAddress :execrows
UPDATE identity.addresses SET is_default = true, updated_at = now() WHERE id = $1 AND user_id = $2;

-- name: PromoteNewestAddress :exec
UPDATE identity.addresses SET is_default = true
WHERE id = (SELECT a.id FROM identity.addresses a WHERE a.user_id = $1 ORDER BY a.created_at DESC LIMIT 1);

-- name: CreatePartnerUser :one
INSERT INTO identity.users (email, password_hash, full_name, date_of_birth)
VALUES (@email, @password_hash, @full_name, @date_of_birth)
RETURNING id;

-- name: RemoveRole :exec
DELETE FROM identity.user_roles WHERE user_id = @user_id AND role = @role;

-- name: UserContacts :many
-- For the notification service (#26): where to reach active users.
SELECT id, coalesce(phone, '')::text AS phone, coalesce(email::text, '')::text AS email, full_name
FROM identity.users WHERE id = ANY(@ids::uuid[]) AND status = 'active';

-- Admin operations (#30)

-- name: ListStaff :many
-- Everyone who can use the admin panel, with their staff roles.
SELECT u.id, u.email, u.full_name, u.status, u.totp_enabled, u.created_at,
       array_agg(r.role ORDER BY r.role)::text[] AS roles
FROM identity.users u JOIN identity.user_roles r ON r.user_id = u.id
WHERE r.role IN ('admin', 'staff_ops', 'staff_support', 'staff_catalog', 'staff_finance', 'staff_marketing')
GROUP BY u.id ORDER BY u.full_name;

-- name: RemoveStaffRoles :exec
DELETE FROM identity.user_roles
WHERE user_id = @user_id AND role IN ('admin', 'staff_ops', 'staff_support', 'staff_catalog', 'staff_finance', 'staff_marketing');

-- name: CountAdmins :one
SELECT count(*)::int FROM identity.user_roles r JOIN identity.users u ON u.id = r.user_id
WHERE r.role = 'admin' AND u.status = 'active';

-- name: AuditEvents :many
-- Newest first; before_id pages back. actor_id filters to one person.
SELECT e.id, e.at, e.actor_id, coalesce(u.full_name, '')::text AS actor_name, coalesce(u.email::text, '')::text AS actor_email,
       e.roles, e.service, e.method, e.path, e.status, e.body, e.ip
FROM audit.events e LEFT JOIN identity.users u ON u.id = e.actor_id
WHERE (sqlc.narg('before_id')::bigint IS NULL OR e.id < sqlc.narg('before_id'))
  AND (sqlc.narg('actor_id')::uuid IS NULL OR e.actor_id = sqlc.narg('actor_id'))
ORDER BY e.id DESC LIMIT @max_rows;

-- ---------- Privacy (#31) ----------

-- name: EraseUser :execrows
-- Keeps the id (orders and the ledger point at it) and nothing personal.
UPDATE identity.users SET phone = NULL, email = NULL, password_hash = NULL, totp_secret_enc = NULL, totp_enabled = false,
    full_name = 'Deleted account', date_of_birth = NULL, status = 'deleted', updated_at = now()
WHERE id = @id AND status <> 'deleted';

-- name: DeleteAddressesOf :exec
DELETE FROM identity.addresses WHERE user_id = @user_id;

-- name: DeleteRolesOf :exec
DELETE FROM identity.user_roles WHERE user_id = @user_id;

-- name: DeleteRefreshTokensOf :exec
DELETE FROM identity.refresh_tokens WHERE user_id = @user_id;

-- name: UserProfile :one
SELECT id, phone, email, full_name, date_of_birth, status, created_at FROM identity.users WHERE id = @id;

-- ---------- Restaurant teams (#44) ----------

-- name: TeamMembers :many
-- One row per person and outlet.
SELECT u.id, coalesce(u.email::text, '')::text AS email, u.full_name, u.status, u.totp_enabled, r.role, r.scope_id
FROM identity.user_roles r JOIN identity.users u ON u.id = r.user_id
WHERE r.scope_id = ANY(@restaurant_ids::uuid[]) AND r.role IN ('restaurant_owner', 'restaurant_manager', 'restaurant_staff')
ORDER BY u.full_name, u.id, r.scope_id;

-- name: OpenTeamInvites :many
SELECT * FROM identity.team_invites
WHERE restaurant_ids && @restaurant_ids::uuid[] AND accepted_at IS NULL AND cancelled_at IS NULL AND expires_at > @now
ORDER BY created_at DESC;

-- name: InsertTeamInvite :one
INSERT INTO identity.team_invites (email, role, restaurant_ids, invited_by, token_hash, expires_at)
VALUES (@email, @role, @restaurant_ids::uuid[], @invited_by, @token_hash, @expires_at) RETURNING *;

-- name: CountTeamInvitesSince :one
SELECT count(*)::int FROM identity.team_invites WHERE invited_by = @invited_by AND created_at > @since;

-- name: ReplaceTeamInvites :exec
-- A new invite to the same address replaces the sender's older ones.
UPDATE identity.team_invites SET cancelled_at = now()
WHERE invited_by = @invited_by AND email = @email AND accepted_at IS NULL AND cancelled_at IS NULL;

-- name: CancelTeamInvite :execrows
-- Only somebody who owns every outlet on the invite can take it back.
UPDATE identity.team_invites SET cancelled_at = now()
WHERE id = @id AND restaurant_ids <@ @restaurant_ids::uuid[] AND accepted_at IS NULL AND cancelled_at IS NULL;

-- name: TeamInviteByToken :one
SELECT i.*, u.full_name AS inviter,
       EXISTS (SELECT 1 FROM identity.users m WHERE m.email = i.email) AS has_account
FROM identity.team_invites i JOIN identity.users u ON u.id = i.invited_by
WHERE i.token_hash = @token_hash;

-- name: AcceptTeamInvite :one
-- Works once; the outlets still owned by the inviter are what counts.
UPDATE identity.team_invites i SET accepted_at = now()
WHERE i.token_hash = @token_hash AND i.accepted_at IS NULL AND i.cancelled_at IS NULL AND i.expires_at > @now
RETURNING i.email, i.role,
    ARRAY(SELECT r.scope_id FROM identity.user_roles r WHERE r.user_id = i.invited_by AND r.role = 'restaurant_owner'
          AND r.scope_id = ANY(i.restaurant_ids))::uuid[] AS restaurant_ids;

-- name: OwnersAmong :many
-- Outlets where this person is an owner.
SELECT scope_id FROM identity.user_roles
WHERE user_id = @user_id AND role = 'restaurant_owner' AND scope_id = ANY(@restaurant_ids::uuid[]);

-- name: RemoveTeamRoles :execrows
DELETE FROM identity.user_roles
WHERE user_id = @user_id AND scope_id = ANY(@restaurant_ids::uuid[]) AND role IN ('restaurant_manager', 'restaurant_staff');

-- name: UserCards :many
-- Names and status for the fraud queues (#53); disabled users included.
SELECT id, coalesce(phone, '')::text AS phone, full_name, status FROM identity.users WHERE id = ANY(@ids::uuid[]);
