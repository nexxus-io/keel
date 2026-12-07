-- Profile version is independent of the authentication/session version.
ALTER TABLE identity.accounts
    ADD COLUMN display_name text NOT NULL DEFAULT '',
    ADD COLUMN email text NOT NULL DEFAULT '',
    ADD COLUMN phone text NOT NULL DEFAULT '',
    ADD COLUMN profile_version bigint NOT NULL DEFAULT 1 CHECK (profile_version >= 1);
ALTER TABLE identity.accounts
    ADD CONSTRAINT identity_account_display_name_length CHECK (char_length(display_name) <= 120),
    ADD CONSTRAINT identity_account_email_length CHECK (octet_length(email) <= 254),
    ADD CONSTRAINT identity_account_phone_length CHECK (char_length(phone) <= 32);
