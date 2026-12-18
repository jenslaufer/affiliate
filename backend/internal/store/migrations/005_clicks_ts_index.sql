-- PruneClicks filters on ts alone; without this index the daily run scans the table under the write lock.
CREATE INDEX clicks_ts ON clicks(ts);
