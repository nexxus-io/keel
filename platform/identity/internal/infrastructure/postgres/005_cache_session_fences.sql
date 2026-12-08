-- Cache-backed sessions retain only a row for serializing authorization and revocation.
ALTER TABLE identity.sessions ALTER COLUMN refresh_hash DROP NOT NULL;
