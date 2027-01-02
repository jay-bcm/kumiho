package database

import (
	"database/sql"
	"log"
	"sort"

	"github.com/aha-hyeong/kumiho/backend/internal/model"
	"github.com/aha-hyeong/kumiho/backend/internal/util"
)

// migrateCompactPagesManifest adds compact per-chapter page manifest columns
// (pages_manifest, first_page_path, first_page_number) and migrates any existing
// rows from the pages table into chapters via a single sequential table scan
// followed by DROP+CREATE of pages (avoids 22M random index lookups and row-by-row DELETEs).
func migrateCompactPagesManifest() error {
	if err := addColumn("chapters", "pages_manifest", "BLOB"); err != nil {
		return err
	}
	if err := addColumn("chapters", "first_page_path", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumn("chapters", "first_page_number", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}

	var totalLegacy int64
	if err := DB.QueryRow(`SELECT COUNT(*) FROM pages`).Scan(&totalLegacy); err != nil || totalLegacy == 0 {
		return err
	}

	log.Printf("[Migration 50] Compacting %d legacy page rows into chapters.pages_manifest (sequential scan)...", totalLegacy)

	type chapterBatch struct {
		chapterID   string
		manifest    []byte
		firstPath   string
		firstNumber int
	}

	const flushBatchSize = 2000
	seenChapters := make(map[string]struct{}, 65536)

	flush := func(batch []chapterBatch) error {
		if len(batch) == 0 {
			return nil
		}
		tx, err := DB.Begin()
		if err != nil {
			return err
		}
		stmtUpd, err := tx.Prepare(`UPDATE chapters SET pages_manifest = ?, first_page_path = ?, first_page_number = ? WHERE id = ?`)
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		defer func() { _ = stmtUpd.Close() }()

		for _, b := range batch {
			if _, err := stmtUpd.Exec(b.manifest, b.firstPath, b.firstNumber, b.chapterID); err != nil {
				_ = tx.Rollback()
				return err
			}
		}
		return tx.Commit()
	}

	// Pure sequential table scan (no ORDER BY -> zero random index seeks across 22M rows).
	// Rows inserted during scans are naturally grouped by chapter_id; if a chapter is split
	// across non-contiguous blocks, we merge with its previously flushed manifest.
	rows, err := DB.Query(`SELECT chapter_id, page_number, path, width, height FROM pages`)
	if err != nil {
		return err
	}

	batch := make([]chapterBatch, 0, flushBatchSize)
	var curCID string
	var curPages []model.Page
	var processedChapters int64

	emitChapter := func() error {
		if curCID == "" || len(curPages) == 0 {
			return nil
		}
		if _, alreadyFlushed := seenChapters[curCID]; alreadyFlushed {
			// Rare non-contiguous chapter: flush pending batch first, then merge with stored manifest.
			if len(batch) > 0 {
				if fErr := flush(batch); fErr != nil {
					return fErr
				}
				batch = batch[:0]
			}
			var prevBlob []byte
			if err := DB.QueryRow(`SELECT pages_manifest FROM chapters WHERE id = ?`, curCID).Scan(&prevBlob); err == nil && len(prevBlob) > 0 {
				if prevPages, dErr := util.DecodePageManifest(curCID, prevBlob); dErr == nil {
					curPages = append(prevPages, curPages...)
				}
			}
		} else {
			seenChapters[curCID] = struct{}{}
			processedChapters++
		}

		sort.SliceStable(curPages, func(i, j int) bool {
			return curPages[i].PageNumber < curPages[j].PageNumber
		})
		blob, encErr := util.EncodePageManifest(curPages)
		if encErr != nil {
			return encErr
		}
		batch = append(batch, chapterBatch{
			chapterID:   curCID,
			manifest:    blob,
			firstPath:   curPages[0].Path,
			firstNumber: curPages[0].PageNumber,
		})
		if len(batch) >= flushBatchSize {
			if fErr := flush(batch); fErr != nil {
				return fErr
			}
			batch = batch[:0]
			if processedChapters%50000 == 0 {
				log.Printf("[Migration 50] Compacted %d chapters...", processedChapters)
			}
		}
		return nil
	}

	for rows.Next() {
		var cid, path string
		var pageNum int
		var w, h sql.NullInt64
		if scanErr := rows.Scan(&cid, &pageNum, &path, &w, &h); scanErr != nil {
			_ = rows.Close()
			return scanErr
		}
		if cid != curCID {
			if err := emitChapter(); err != nil {
				_ = rows.Close()
				return err
			}
			curCID = cid
			curPages = curPages[:0]
		}
		curPages = append(curPages, model.Page{
			ChapterID:  cid,
			PageNumber: pageNum,
			Path:       path,
			Width:      int(w.Int64),
			Height:     int(h.Int64),
		})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	if err := emitChapter(); err != nil {
		return err
	}
	if err := flush(batch); err != nil {
		return err
	}

	// DROP + recreate pages table instead of row-by-row DELETE (0.2s vs 15+ min on 22M rows).
	if _, err := DB.Exec(`
		DROP TABLE pages;
		CREATE TABLE pages (
			id TEXT PRIMARY KEY,
			chapter_id TEXT NOT NULL REFERENCES chapters(id) ON DELETE CASCADE,
			page_number INTEGER NOT NULL,
			path TEXT NOT NULL,
			width INTEGER DEFAULT 0,
			height INTEGER DEFAULT 0
		);
		CREATE INDEX idx_pages_chapter ON pages(chapter_id);
	`); err != nil {
		return err
	}

	// Clear stale legacy UUID cover_page_id cache so FindCoverPage refills virtual IDs on next access.
	_, _ = DB.Exec(`UPDATE series SET cover_page_id = NULL WHERE cover_page_id IS NOT NULL AND instr(cover_page_id, ':') = 0`)
	log.Printf("[Migration 50] Completed compacting %d chapters (%d legacy rows removed).", processedChapters, totalLegacy)
	return nil
}
