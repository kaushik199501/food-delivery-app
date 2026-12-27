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
