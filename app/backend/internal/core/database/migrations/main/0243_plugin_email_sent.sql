-- Emails plugins sent, one row per person, so asking again with the same
-- send_id never reaches someone twice, also after a restart. person is a
-- keyed hash, never the address. A row still 'sending' when nothing is being
-- sent means HolyArrs stopped in the middle: it may have arrived.
CREATE TABLE plugin_email_sent (
    plugin_id TEXT NOT NULL,
    send_id   TEXT NOT NULL,
    person    TEXT NOT NULL,
    state     TEXT NOT NULL CHECK (state IN ('sending', 'sent', 'unclear', 'refused', 'again')),
    at        TEXT NOT NULL,
    PRIMARY KEY (plugin_id, send_id, person)
);
CREATE INDEX plugin_email_sent_at ON plugin_email_sent(plugin_id, at);
