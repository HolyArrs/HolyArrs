-- Events lookup indexes for slot filtering and release retention pruning.
CREATE INDEX IF NOT EXISTS events_slot ON events(slot_id)
    WHERE slot_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS events_release_id ON events(CAST(json_extract(data, '$.release_id') AS INTEGER))
    WHERE json_extract(data, '$.release_id') IS NOT NULL;
