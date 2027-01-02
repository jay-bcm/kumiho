package repository

import (
	"database/sql"
	"sort"

	"github.com/aha-hyeong/kumiho/backend/internal/database"
	"github.com/aha-hyeong/kumiho/backend/internal/model"
	"github.com/aha-hyeong/kumiho/backend/internal/util"

	"github.com/google/uuid"
)

type PageRepository struct{}

func NewPageRepository() *PageRepository {
	return &PageRepository{}
}

// Create 새 페이지 생성 (레거시 단건 호출 호환)
func (r *PageRepository) Create(db database.Queryer, page *model.Page) error {
	db = database.GetQueryer(db)
	page.ID = uuid.New().String()

	_, err := db.Exec(
		`INSERT INTO pages (id, chapter_id, page_number, path, width, height) VALUES (?, ?, ?, ?, ?, ?)`,
		page.ID, page.ChapterID, page.PageNumber, page.Path, page.Width, page.Height,
	)
	return err
}

// CreateBatch 여러 페이지 일괄 생성.
// 챕터별로 pages_manifest(zlib BLOB)와 first_page_path/first_page_number를 단일 UPDATE로 저장한다.
func (r *PageRepository) CreateBatch(db database.Queryer, pages []model.Page) error {
	if len(pages) == 0 {
		return nil
	}
	db = database.GetQueryer(db)

	byChapter := make(map[string][]int)
	chapterOrder := make([]string, 0, 1)
	for i := range pages {
		cid := pages[i].ChapterID
		if _, exists := byChapter[cid]; !exists {
			chapterOrder = append(chapterOrder, cid)
		}
		byChapter[cid] = append(byChapter[cid], i)
	}

	for _, cid := range chapterOrder {
		idxs := byChapter[cid]
		group := make([]model.Page, len(idxs))
		for j, idx := range idxs {
			pages[idx].ID = util.FormatVirtualPageID(cid, pages[idx].PageNumber)
			group[j] = pages[idx]
		}
		sort.SliceStable(group, func(a, b int) bool {
			return group[a].PageNumber < group[b].PageNumber
		})

		blob, err := util.EncodePageManifest(group)
		if err != nil {
			return err
		}
		if _, err := db.Exec(
			`UPDATE chapters SET pages_manifest = ?, first_page_path = ?, first_page_number = ? WHERE id = ?`,
			blob, group[0].Path, group[0].PageNumber, cid,
		); err != nil {
			return err
		}
	}

	return nil
}

// FindByChapterID 챕터 ID로 페이지 목록 조회 (manifest 우선, 레거시 pages 테이블 fallback)
func (r *PageRepository) FindByChapterID(db database.Queryer, chapterID string) ([]model.Page, error) {
	db = database.GetQueryer(db)

	var manifest []byte
	err := db.QueryRow(`SELECT pages_manifest FROM chapters WHERE id = ?`, chapterID).Scan(&manifest)
	if err == nil && len(manifest) > 0 {
		return util.DecodePageManifest(chapterID, manifest)
	}
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}

	rows, err := db.Query(
		`SELECT id, chapter_id, page_number, path, width, height FROM pages WHERE chapter_id = ? ORDER BY page_number`,
		chapterID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var pages []model.Page
	for rows.Next() {
		var p model.Page
		if err := rows.Scan(&p.ID, &p.ChapterID, &p.PageNumber, &p.Path, &p.Width, &p.Height); err != nil {
			return nil, err
		}
		pages = append(pages, p)
	}
	return pages, nil
}

// FindByID ID로 페이지 조회 (가상 ID "<chapterID>:<pageNumber>" 우선, 레거시 UUID fallback)
func (r *PageRepository) FindByID(db database.Queryer, id string) (*model.Page, error) {
	db = database.GetQueryer(db)

	if chapterID, pageNum, ok := util.ParseVirtualPageID(id); ok {
		var manifest []byte
		var firstPath string
		var firstNum int
		err := db.QueryRow(
			`SELECT pages_manifest, first_page_path, first_page_number FROM chapters WHERE id = ?`,
			chapterID,
		).Scan(&manifest, &firstPath, &firstNum)
		if err != nil {
			return nil, err
		}
		// Fast path for cover/first page without decompressing manifest.
		if firstPath != "" && pageNum == firstNum && len(manifest) == 0 {
			return &model.Page{
				ID:         id,
				ChapterID:  chapterID,
				PageNumber: firstNum,
				Path:       firstPath,
			}, nil
		}
		if len(manifest) > 0 {
			pages, err := util.DecodePageManifest(chapterID, manifest)
			if err != nil {
				return nil, err
			}
			for i := range pages {
				if pages[i].PageNumber == pageNum {
					p := pages[i]
					return &p, nil
				}
			}
			return nil, sql.ErrNoRows
		}
	}

	var p model.Page
	err := db.QueryRow(
		`SELECT id, chapter_id, page_number, path, width, height FROM pages WHERE id = ?`,
		id,
	).Scan(&p.ID, &p.ChapterID, &p.PageNumber, &p.Path, &p.Width, &p.Height)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// Update 페이지 정보 업데이트 (가상 ID면 manifest 내 해당 페이지 치수 갱신, 레거시 UUID면 pages 테이블 갱신)
func (r *PageRepository) Update(db database.Queryer, page *model.Page) error {
	db = database.GetQueryer(db)

	if chapterID, pageNum, ok := util.ParseVirtualPageID(page.ID); ok {
		var manifest []byte
		err := db.QueryRow(`SELECT pages_manifest FROM chapters WHERE id = ?`, chapterID).Scan(&manifest)
		if err != nil {
			return err
		}
		if len(manifest) > 0 {
			pages, err := util.DecodePageManifest(chapterID, manifest)
			if err != nil {
				return err
			}
			changed := false
			for i := range pages {
				if pages[i].PageNumber == pageNum {
					if pages[i].Width != page.Width || pages[i].Height != page.Height {
						pages[i].Width = page.Width
						pages[i].Height = page.Height
						changed = true
					}
					break
				}
			}
			if !changed {
				return nil
			}
			blob, err := util.EncodePageManifest(pages)
			if err != nil {
				return err
			}
			_, err = db.Exec(`UPDATE chapters SET pages_manifest = ? WHERE id = ?`, blob, chapterID)
			return err
		}
	}

	_, err := db.Exec(
		`UPDATE pages SET width = ?, height = ? WHERE id = ?`,
		page.Width, page.Height, page.ID,
	)
	return err
}
