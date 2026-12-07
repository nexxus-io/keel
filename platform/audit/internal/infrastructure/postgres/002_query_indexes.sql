-- Support the descending ID cursor with the most common exact-match filters.
CREATE INDEX audit_events_actor_id_desc ON audit.events (actor_id, id DESC);
CREATE INDEX audit_events_action_id_desc ON audit.events (action, id DESC);
