-- Retain a versioned tombstone so restoring module defaults cannot reset the
-- optimistic concurrency counter to zero.
ALTER TABLE navigation.entry_overrides ADD COLUMN use_default boolean NOT NULL DEFAULT false;
