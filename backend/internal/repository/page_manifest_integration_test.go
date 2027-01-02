package repository

import (
	"path/filepath"
	"testing"

	"github.com/aha-hyeong/kumiho/backend/internal/database"
	"github.com/aha-hyeong/kumiho/backend/internal/model"
)

func TestCompactPageManifestLifecycleAndCompat(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "manifest.db")
	if err := database.Connect(dbPath); err != nil {
		t.Fatalf("database.Connect failed: %v", err)
	}
	defer func() { _ = database.Close() }()

	_, err := database.DB.Exec(`
		INSERT INTO users(id, username, nickname, password_hash, role) VALUES ('u1', 'u1', 'U1', 'h', 'USER');
		INSERT INTO libraries(id, name, type, library_type) VALUES ('lib1', 'Lib1', 'LOCAL', 'comic');
		INSERT INTO libraries(id, name, type, library_type) VALUES ('lib2', 'Lib2', 'LOCAL', 'comic');
		INSERT INTO user_libraries(user_id, library_id) VALUES ('u1', 'lib1');
		INSERT INTO series(id, library_id, title, path) VALUES ('s1', 'lib1', 'S1', '/s1');
		INSERT INTO volumes(id, series_id, title, path, volume_number) VALUES ('v1', 's1', 'V1', '/s1/v1', 1);
		INSERT INTO chapters(id, volume_id, title, path, chapter_number, page_count) VALUES ('c1', 'v1', 'C1', '/s1/v1.cbz', 1, 3);
	`)
	if err != nil {
		t.Fatalf("seed failed: %v", err)
	}

	pageRepo := NewPageRepository()
	pages := []model.Page{
		{ChapterID: "c1", PageNumber: 1, Path: "0001.jpg"},
		{ChapterID: "c1", PageNumber: 2, Path: "0002.jpg"},
		{ChapterID: "c1", PageNumber: 3, Path: "0003.jpg"},
	}
	if err := pageRepo.CreateBatch(nil, pages); err != nil {
		t.Fatalf("CreateBatch failed: %v", err)
	}

	// Verify 0 rows inserted into legacy pages table.
	var legacyCount int
	if err := database.DB.QueryRow(`SELECT COUNT(*) FROM pages`).Scan(&legacyCount); err != nil {
		t.Fatal(err)
	}
	if legacyCount != 0 {
		t.Fatalf("expected 0 legacy pages rows, got %d", legacyCount)
	}

	// FindByChapterID
	gotPages, err := pageRepo.FindByChapterID(nil, "c1")
	if err != nil || len(gotPages) != 3 {
		t.Fatalf("FindByChapterID = %d, err=%v", len(gotPages), err)
	}
	if gotPages[0].ID != "c1:1" || gotPages[2].Path != "0003.jpg" {
		t.Fatalf("unexpected pages: %+v", gotPages)
	}

	// Update lazy dimensions + FindByID
	gotPages[1].Width = 1080
	gotPages[1].Height = 1920
	if err := pageRepo.Update(nil, &gotPages[1]); err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	p2, err := pageRepo.FindByID(nil, "c1:2")
	if err != nil || p2.Width != 1080 || p2.Height != 1920 {
		t.Fatalf("FindByID after Update = %+v, err=%v", p2, err)
	}

	// Library access check with virtual page ID
	userRepo := NewUserRepository()
	hidden, err := userRepo.IsHiddenFromUser(nil, "u1", LibraryResourcePage, "c1:2")
	if err != nil || hidden {
		t.Fatalf("expected u1 to access c1:2, hidden=%v err=%v", hidden, err)
	}

	// Chapter / Volume / Series first-page & cover-page queries
	chRepo := NewChapterRepository()
	if id, err := chRepo.GetFirstPageID(nil, "c1"); err != nil || id != "c1:1" {
		t.Fatalf("Chapter.GetFirstPageID = %q, err=%v", id, err)
	}
	volRepo := NewVolumeRepository()
	if id, err := volRepo.GetFirstPageID(nil, "v1"); err != nil || id != "c1:1" {
		t.Fatalf("Volume.GetFirstPageID = %q, err=%v", id, err)
	}
	if batch, err := volRepo.GetFirstPageIDsBatch(nil, []string{"v1"}); err != nil || batch["v1"] != "c1:1" {
		t.Fatalf("Volume.GetFirstPageIDsBatch = %v, err=%v", batch, err)
	}
	seriesRepo := NewSeriesRepository()
	if id, err := seriesRepo.GetFirstPageID(nil, "s1"); err != nil || id != "c1:1" {
		t.Fatalf("Series.GetFirstPageID = %q, err=%v", id, err)
	}
	if batch, err := seriesRepo.GetFirstPageIDsBatch(nil, []string{"s1"}); err != nil || batch["s1"] != "c1:1" {
		t.Fatalf("Series.GetFirstPageIDsBatch = %v, err=%v", batch, err)
	}
	cover, err := seriesRepo.FindCoverPage("s1")
	if err != nil || cover == nil || cover.ID != "c1:1" || cover.Path != "0001.jpg" {
		t.Fatalf("Series.FindCoverPage = %+v, err=%v", cover, err)
	}
}
