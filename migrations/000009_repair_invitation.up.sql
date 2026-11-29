CREATE TABLE repair_invitation (
    email text PRIMARY KEY,
    token_hash text NOT NULL UNIQUE,
    invited_by text NOT NULL,
    expires_at timestamptz NOT NULL,
    accepted_subject text,
    accepted_member text
);
