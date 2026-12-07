CREATE TABLE navigation.entry_overrides (
    owner text NOT NULL CHECK (owner ~ '^[a-z][a-z0-9-]{0,63}$'),
    entry_id text NOT NULL CHECK (entry_id ~ '^[a-z][a-z0-9-]{0,63}$'),
    title text NOT NULL CHECK (octet_length(title) BETWEEN 1 AND 240),
    icon text NOT NULL CHECK (icon = '' OR icon ~ '^[a-z][a-z0-9-]{0,63}$'),
    sort_order integer NOT NULL CHECK (sort_order BETWEEN -100000 AND 100000),
    hidden boolean NOT NULL,
    version bigint NOT NULL CHECK (version >= 1),
    PRIMARY KEY (owner, entry_id)
);
