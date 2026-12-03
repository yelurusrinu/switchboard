package store

import "fmt"

// Migration 906: must sort after fieldlog_rules.go (905); Go runs init() in file-name order.
// Uploads, tips, actions and voice logs survive a switch of organisation type, so each row
// is stamped with the type it was made under and reads show only the current one.
func init() {
	stmts := []string{}
	for _, t := range scopedTables {
		stmts = append(stmts,
			fmt.Sprintf(`ALTER TABLE %s ADD COLUMN pack TEXT NOT NULL DEFAULT ''`, t),
			fmt.Sprintf(`UPDATE %s SET pack = %s`, t, currentPack),
			fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS %s_pack AFTER INSERT ON %s WHEN NEW.pack = '' BEGIN UPDATE %s SET pack = %s WHERE rowid = NEW.rowid; END`, t, t, t, currentPack),
		)
	}
	migrations = append(migrations, migration{version: 906, name: "scope voice data to the organisation type", stmts: stmts})
}

var scopedTables = []string{"field_docs", "voice_actions", "voice_log", "voice_turns"}

const currentPack = `COALESCE((SELECT value FROM voice_config WHERE key = 'org_pack'), '')`

const inPack = `pack IN ('', ` + currentPack + `)`
