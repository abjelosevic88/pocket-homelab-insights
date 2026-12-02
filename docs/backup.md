# Backup and restore

- `pocket-insights backup [-o FILE]` (or Settings → Backup & data, admins) writes a consistent copy of the SQLite database with `VACUUM INTO`: links, sources, the record of every pull, tombstones, reviews, settings.
- The Parquet snapshots in `DATA_DIR/lake` are copies of the person's apps. Backing them up is optional: the next pull makes them again.
- `DATA_DIR/admin/admin.duckdb` is the admins' store (the box's numbers). It keeps history longer than the source apps do, so back it up if that history matters; after a restore, a source whose link is now off is hidden at once and deleted at the next round, and every cost shared with the admins is deleted (people share again).

## After a restore

A list of revocations or deletions kept inside Insights is as old as the backup it came back from. So when Insights starts on a restored data folder (a `RESTORED` file in `DATA_DIR`, or a heartbeat older than `RESTORE_GAP`):

1. every person's data stays hidden;
2. Insights asks Pocket Core about every link: data from a link that is now off is deleted;
3. each source is pulled again in full; records that the app no longer has are tombstoned (hidden at once, then removed from every Parquet file);
4. only then is the source shown again. A source that cannot be reached stays hidden, and the coverage calendar says so.

Touch `DATA_DIR/RESTORED` before starting a restored copy to be sure the gate runs.
