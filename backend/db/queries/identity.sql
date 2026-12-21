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
