package library

import (
	"context"
	"database/sql"
)

// LinkPairs sets assets.edit_id on each live RAW (.arw) to the live export (.jpg, .jpeg, .png) of the same event (the
// first two key segments) with the same name in any case, and clears it where the rule no longer holds. A name with more
// than one RAW in the event is ambiguous and links nothing; with more than one edit the lowest id wins. Safe to run again.
func LinkPairs(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE assets SET edit_id = NULL WHERE edit_id IS NOT NULL`); err != nil {
		return err
	}
	// ev is the key up to the second slash (a key with fewer than two folders pairs nothing); stem the file name without
	// its extension, lower case.
	if _, err := tx.ExecContext(ctx, `WITH q AS (
			SELECT id, lower(key) AS k, instr(key, '/') AS s1, instr(substr(key, instr(key, '/') + 1), '/') AS s2, key
			FROM assets WHERE kind = 'photo' AND deleted_at IS NULL AND hidden = 0
		), p AS (
			SELECT id, k, substr(key, 1, s1 + s2) AS ev FROM q WHERE s1 > 0 AND s2 > 0
		), n AS (
			SELECT id, k, ev, substr(k, length(rtrim(k, replace(k, '/', ''))) + 1) AS name FROM p
		), s AS (
			SELECT id, k, ev, rtrim(name, replace(name, '.', '')) AS stem FROM n
		), raws AS (
			SELECT ev, stem, MIN(id) AS id FROM s WHERE k LIKE '%.arw' GROUP BY ev, stem HAVING COUNT(*) = 1
		), edits AS (
			SELECT ev, stem, MIN(id) AS id FROM s WHERE k LIKE '%.jpg' OR k LIKE '%.jpeg' OR k LIKE '%.png' GROUP BY ev, stem
		)
		UPDATE assets SET edit_id = (SELECT e.id FROM raws r JOIN edits e USING (ev, stem) WHERE r.id = assets.id)
		WHERE id IN (SELECT r.id FROM raws r JOIN edits e USING (ev, stem))`); err != nil {
		return err
	}
	return tx.Commit()
}
