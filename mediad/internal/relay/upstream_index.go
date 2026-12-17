package relay

import (
	"context"
	"database/sql"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"mediad/internal/config"
	_ "modernc.org/sqlite"
)

// Keep signed URLs and credentials exclusively in the private .remote files.
// The two triggers also handle replacement of an existing task/file pair.
const upstreamSchema = `
CREATE TABLE IF NOT EXISTS domains (domain TEXT PRIMARY KEY, n INTEGER NOT NULL, latest INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS links (
    task TEXT NOT NULL, file TEXT NOT NULL, domain TEXT NOT NULL, recorded INTEGER NOT NULL,
    PRIMARY KEY(task,file)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS by_domain ON links(domain, recorded DESC, task, file);
CREATE TRIGGER IF NOT EXISTS add_link AFTER INSERT ON links BEGIN
    INSERT INTO domains VALUES(NEW.domain,1,NEW.recorded)
    ON CONFLICT(domain) DO UPDATE SET n=n+1, latest=max(latest,excluded.latest);
END;
CREATE TRIGGER IF NOT EXISTS remove_link AFTER DELETE ON links BEGIN
    DELETE FROM domains WHERE domain=OLD.domain AND n=1;
    UPDATE domains SET n=n-1, latest=CASE WHEN latest=OLD.recorded THEN
        (SELECT recorded FROM links WHERE domain=OLD.domain ORDER BY recorded DESC LIMIT 1)
        ELSE latest END WHERE domain=OLD.domain;
END;`

type upstreamIndex struct {
	db         *sql.DB
	indexing   atomic.Bool
	incomplete atomic.Bool
}

func openUpstreamIndex(root string) (*upstreamIndex, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(root, ".upstream-links.db")
	db, err := sql.Open("sqlite", path+"?_pragma=recursive_triggers(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(upstreamSchema); err != nil {
		db.Close()
		return nil, err
	}
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		db.Close()
		return nil, err
	}
	idx := &upstreamIndex{db: db}
	idx.indexing.Store(version == 0)
	return idx, nil
}

// StartUpstreamIndex runs before task recovery. Only the first import needs to
// enumerate the results directory. Neither startup nor admin reads wait for it.
func (t *Tracker) StartUpstreamIndex() {
	idx, err := openUpstreamIndex(t.stager.Root)
	if err != nil {
		t.logger.Printf("[mediad] open upstream link index: %v", err)
		return
	}
	t.store.upstream = idx
	if idx.indexing.Load() {
		t.wg.Go(func() {
			if err := idx.backfill(t.ctx, t.stager.Root); err != nil && t.ctx.Err() == nil {
				t.logger.Printf("[mediad] import upstream links: %v", err)
			}
		})
	}
}

// A catalog failure must not turn a successful generation or deletion into a failure.
func (idx *upstreamIndex) update(query string, args ...any) {
	if idx == nil {
		return
	}
	if _, err := idx.db.Exec(query, args...); err != nil {
		idx.incomplete.Store(true)
		log.Printf("[mediad] update upstream link index: %v", err)
		_, _ = idx.db.Exec("PRAGMA user_version=0")
	}
}

func (idx *upstreamIndex) record(task, file, host string) {
	idx.update(`INSERT OR REPLACE INTO links VALUES(?,?,?,?)`, task, file, config.UpstreamMainDomain(host), time.Now().UnixNano())
}

func (idx *upstreamIndex) removeTask(task string) {
	idx.update(`DELETE FROM links WHERE task=?`, task)
}

func (idx *upstreamIndex) removeFile(task, file string) {
	idx.update(`DELETE FROM links WHERE task=? AND file=?`, task, file)
}

// Iterate without sorting or keeping a slice of every task directory.
func readEntries(ctx context.Context, path string, visit func(os.DirEntry) error) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	for {
		entries, err := dir.ReadDir(256)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := visit(entry); err != nil {
				return err
			}
		}
	}
}

type upstreamCandidate struct {
	task, file, domain string
}

func (idx *upstreamIndex) backfill(ctx context.Context, root string) (err error) {
	defer func() {
		if err != nil {
			idx.incomplete.Store(true)
		}
		idx.indexing.Store(false)
	}()
	batch := make([]upstreamCandidate, 0, 64)
	err = readEntries(ctx, root, func(dir os.DirEntry) error {
		if !dir.IsDir() || !safeID(dir.Name()) {
			return nil
		}
		task := dir.Name()
		err := readEntries(ctx, filepath.Join(root, task), func(entry os.DirEntry) error {
			file, ok := strings.CutSuffix(entry.Name(), ".remote")
			if !ok || !entry.Type().IsRegular() || !validFileID(file) {
				return nil
			}
			f, err := os.Open(filepath.Join(root, task, entry.Name()))
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			mapping, err := readRemoteFile(f)
			f.Close()
			if err != nil {
				return nil
			}
			u, _ := url.Parse(mapping.URL)
			batch = append(batch, upstreamCandidate{task, file, config.UpstreamMainDomain(u.Hostname())})
			if len(batch) < cap(batch) {
				return nil
			}
			err = idx.importBatch(ctx, root, batch)
			batch = batch[:0]
			return err
		})
		if os.IsNotExist(err) {
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	if len(batch) > 0 {
		if err := idx.importBatch(ctx, root, batch); err != nil {
			return err
		}
	}
	if !idx.incomplete.Load() {
		_, err = idx.db.ExecContext(ctx, "PRAGMA user_version=1")
	}
	return err
}

func (idx *upstreamIndex) importBatch(ctx context.Context, root string, batch []upstreamCandidate) error {
	tx, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO links VALUES(?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, item := range batch {
		// Check existence while serialized with deletes. INSERT OR IGNORE leaves
		// any newer mapping written by a live task in place.
		info, err := os.Lstat(filepath.Join(root, item.task, item.file+".remote"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if _, err := stmt.ExecContext(ctx, item.task, item.file, item.domain, info.ModTime().UnixNano()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Read the small domain summary and only the requested page of file locations.
// Release SQLite before opening any of the private mappings.
func (idx *upstreamIndex) page(ctx context.Context, domain string, offset, size int) (map[string]*upstreamDomain, []upstreamLink, error) {
	groups := make(map[string]*upstreamDomain)
	links := []upstreamLink{}
	tx, err := idx.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT domain,n,latest FROM domains`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var group upstreamDomain
		var latest int64
		if err := rows.Scan(&group.Domain, &group.Count, &latest); err != nil {
			return nil, nil, err
		}
		group.LastSeenAt = time.Unix(0, latest).UTC()
		groups[group.Domain] = &group
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if domain == "" || groups[domain] == nil || offset >= groups[domain].Count {
		return groups, links, nil
	}
	rows, err = tx.QueryContext(ctx, `SELECT task,file,recorded FROM links WHERE domain=?
        ORDER BY recorded DESC, task, file LIMIT ? OFFSET ?`, domain, size, offset)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var link upstreamLink
		var recorded int64
		if err := rows.Scan(&link.TaskID, &link.FileID, &recorded); err != nil {
			return nil, nil, err
		}
		link.RecordedAt = time.Unix(0, recorded).UTC()
		links = append(links, link)
	}
	return groups, links, rows.Err()
}
