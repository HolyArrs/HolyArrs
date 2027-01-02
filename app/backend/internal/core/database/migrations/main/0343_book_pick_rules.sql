-- Ready-made Pick rules for ebooks and audiobooks. Each must match its domain
-- function (EbookFirst, AudiobookStandard). Existing book Versions still
-- pointing to movie/show Pick rules move to their form's preset.

INSERT INTO pick_rules (created_at, created_by, updated_at, updated_by, name, kinds, revision, preset, body)
SELECT strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), '{"kind":"system"}', strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), '{"kind":"system"}',
       'Ebook (EPUB first)', '["ebook"]', 1, 1,
       '{"steps":[{"quality":"pdf","allowed":true},{"quality":"mobi","allowed":true},{"quality":"azw3","allowed":true},{"quality":"epub","allowed":true}],"good_enough_at":"epub","traits":[{"trait":"epub","points":10},{"trait":"azw3","points":5},{"trait":"dual_form","points":-5}],"must_have":[],"never":["sample","executable","password_protected"],"min_points":-10,"size_limits":{},"protocol":{"prefer":"either","wait_minutes_torrent":0,"wait_minutes_usenet":0,"skip_wait_at_good_enough":false},"language":{"wanted":[],"original_ok":true},"order":"quality_then_points","upgrade_min_points":10,"proper_policy":{"mode":"take_any"}}'
WHERE NOT EXISTS (SELECT 1 FROM pick_rules WHERE name = 'Ebook (EPUB first)');

INSERT INTO pick_rules (created_at, created_by, updated_at, updated_by, name, kinds, revision, preset, body)
SELECT strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), '{"kind":"system"}', strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), '{"kind":"system"}',
       'Audiobook (standard)', '["audiobook"]', 1, 1,
       '{"steps":[{"quality":"audio_low","allowed":false},{"quality":"audio_mid","allowed":true},{"quality":"audio_high","allowed":true},{"quality":"audio_lossless","allowed":true}],"good_enough_at":"audio_high","traits":[{"trait":"m4b","points":15},{"trait":"unabridged","points":10},{"trait":"dual_form","points":-5}],"must_have":[],"never":["sample","executable","password_protected"],"min_points":-10,"size_limits":{},"protocol":{"prefer":"either","wait_minutes_torrent":0,"wait_minutes_usenet":0,"skip_wait_at_good_enough":false},"language":{"wanted":[],"original_ok":true},"order":"quality_then_points","upgrade_min_points":10,"proper_policy":{"mode":"take_any"}}'
WHERE NOT EXISTS (SELECT 1 FROM pick_rules WHERE name = 'Audiobook (standard)');

UPDATE versions SET pick_rules_id = (SELECT id FROM pick_rules WHERE name = 'Ebook (EPUB first)' AND kinds LIKE '%"ebook"%')
WHERE book_format = 'ebook'
  AND pick_rules_id NOT IN (SELECT id FROM pick_rules WHERE kinds LIKE '%"ebook"%')
  AND EXISTS (SELECT 1 FROM pick_rules WHERE name = 'Ebook (EPUB first)' AND kinds LIKE '%"ebook"%');

UPDATE versions SET pick_rules_id = (SELECT id FROM pick_rules WHERE name = 'Audiobook (standard)' AND kinds LIKE '%"audiobook"%')
WHERE book_format = 'audiobook'
  AND pick_rules_id NOT IN (SELECT id FROM pick_rules WHERE kinds LIKE '%"audiobook"%')
  AND EXISTS (SELECT 1 FROM pick_rules WHERE name = 'Audiobook (standard)' AND kinds LIKE '%"audiobook"%');
