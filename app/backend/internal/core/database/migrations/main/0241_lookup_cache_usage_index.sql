-- Covering expression index on each answer's kind and stored byte length so
-- Storage usage and cap totals never read cached response blobs.
CREATE INDEX lookup_cache_usage ON lookup_cache(
    CASE WHEN instr(key,'|')>0 THEN substr(key,1,instr(key,'|')-1) ELSE 'other' END,
    length(body)+length(key)
);
