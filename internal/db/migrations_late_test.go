package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing/fstest"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/sqlite"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const (
	// lastSharedVersion is the newest file both histories hold: upstream 4.1.0,
	// which this fork added tmdbTVIdentityVersion to.
	lastSharedVersion     = 20261129113125
	tmdbTVIdentityVersion = 20261218213216
)

var _ = Describe("late migrations", Label("integration", "db"), func() {
	ctx := context.Background()

	open := func() *sql.DB {
		GinkgoHelper()
		db, err := sql.Open("sqlite", "file:"+
			filepath.Join(GinkgoT().TempDir(), "late.db")+
			"?_pragma=foreign_keys(1)")
		Expect(err).NotTo(HaveOccurred())
		db.SetMaxOpenConns(1)
		DeferCleanup(func() { Expect(db.Close()).To(Succeed()) })
		return db
	}

	exec := func(db *sql.DB, query string) {
		GinkgoHelper()
		_, err := db.Exec(query)
		Expect(err).NotTo(HaveOccurred(), query)
	}

	// history is the migration files of one line of releases.
	history := func(keep func(version uint) bool) fs.FS {
		GinkgoHelper()
		files, err := fs.Glob(migrationsFS, "migrations/*.sql")
		Expect(err).NotTo(HaveOccurred())
		out := fstest.MapFS{}
		for _, name := range files {
			version, _, _ := strings.Cut(filepath.Base(name), "_")
			v, err := strconv.ParseUint(version, 10, 64)
			Expect(err).NotTo(HaveOccurred())
			if !keep(uint(v)) {
				continue
			}
			data, err := fs.ReadFile(migrationsFS, name)
			Expect(err).NotTo(HaveOccurred())
			out[name] = &fstest.MapFile{Data: data}
		}
		return out
	}
	upstream := func() fs.FS {
		return history(func(v uint) bool { return v != tmdbTVIdentityVersion })
	}
	fork := func() fs.FS {
		return history(func(v uint) bool {
			return v <= lastSharedVersion || v == tmdbTVIdentityVersion
		})
	}

	// migrateTo brings db to version the way the release that held files did.
	migrateTo := func(db *sql.DB, files fs.FS, version uint) {
		GinkgoHelper()
		src, err := iofs.New(files, "migrations")
		Expect(err).NotTo(HaveOccurred())
		drv, err := sqlite.WithInstance(db, &sqlite.Config{})
		Expect(err).NotTo(HaveOccurred())
		m, err := migrate.NewWithInstance("iofs", src, "sqlite", drv)
		Expect(err).NotTo(HaveOccurred())
		exec(db, "PRAGMA foreign_keys = off")
		if err := m.Migrate(version); !errors.Is(err, migrate.ErrNoChange) {
			Expect(err).NotTo(HaveOccurred())
		}
		exec(db, "PRAGMA foreign_keys = on")
	}

	// seed fills a database at lastSharedVersion with a row for everything the
	// late files rewrite, and for what hangs off the tables they rebuild.
	seed := func(db *sql.DB) {
		GinkgoHelper()
		const at = "'2026-11-30 10:00:00', '2026-11-30 11:00:00'"
		for _, q := range []string{
			`INSERT INTO movies (id, create_time, update_time, title,
			   original_title, year, tmdb_id)
			 VALUES (1, ` + at + `, 'Half-Time', 'Half-Time', 2001, 11)`,
			`INSERT INTO tv_shows (id, create_time, update_time, title, year,
			   tvdb_id, imdb_id, aliases, quality_profile, certification)
			 VALUES (1, ` + at + `, 'Show', 2020, 21, 'tt21', '["Alias"]', 'hd', 'TV-14')`,
			`INSERT INTO seasons (id, create_time, update_time, number,
			   tv_show_seasons) VALUES (1, ` + at + `, 1, 1)`,
			`INSERT INTO episodes (id, create_time, update_time, number, title,
			   season_episodes)
			 VALUES (1, ` + at + `, 1, 'Savez-vous danser', 1),
			        (2, ` + at + `, 2, 'Two', 1)`,
			`INSERT INTO media_files (id, create_time, update_time, path, size,
			   release_group, movie_media_files, episode_media_files)
			 VALUES (1, ` + at + `, '/m/1.mkv', 1, 'Time', 1, NULL),
			        (2, ` + at + `, '/s/1.mkv', 2, 'vous danser', NULL, 1),
			        (3, ` + at + `, '/s/2.mkv', 3, 'REAL', NULL, 2)`,
			`INSERT INTO media_events (id, create_time, update_time, type,
			   payload, movie_events, tv_show_events, episode_events)
			 VALUES (1, ` + at + `, 'added', '{"a":1}', 1, NULL, NULL),
			        (2, ` + at + `, 'added', NULL, NULL, 1, NULL),
			        (3, ` + at + `, 'grabbed', NULL, NULL, NULL, 2)`,
			`INSERT INTO download_records (id, create_time, update_time, title,
			   status, torrent_hash, rejected, movie_download_records,
			   episode_download_records)
			 VALUES (1, ` + at + `, 'Movie.Rel', 'completed', 'aa', true, 1, NULL),
			        (2, ` + at + `, 'Show.S01E02', 'downloading', 'bb', false, NULL, 2)`,
		} {
			exec(db, q)
		}
	}
	// seedTMDBShow adds what only the fork's schema can hold.
	seedTMDBShow := func(db *sql.DB) {
		GinkgoHelper()
		exec(db, `INSERT INTO tv_shows (id, create_time, update_time, title,
			year, tmdb_tv_id) VALUES (2, '2026-12-19 10:00:00',
			'2026-12-19 10:00:00', 'TMDB only', 2025, 31)`)
	}

	query := func(db *sql.DB, q string) []string {
		GinkgoHelper()
		rows, err := db.Query(q)
		Expect(err).NotTo(HaveOccurred(), q)
		defer rows.Close()
		cols, err := rows.Columns()
		Expect(err).NotTo(HaveOccurred())
		out := []string{}
		for rows.Next() {
			values, into := make([]any, len(cols)), make([]any, len(cols))
			for i := range values {
				into[i] = &values[i]
			}
			Expect(rows.Scan(into...)).To(Succeed())
			line := make([]string, len(cols))
			for i, c := range cols {
				line[i] = fmt.Sprintf("%s=%v", c, values[i])
			}
			out = append(out, strings.Join(line, " | "))
		}
		Expect(rows.Err()).NotTo(HaveOccurred())
		return out
	}
	// schema is every table, column, index and foreign key: sqlite_master keeps
	// the statements, foreign keys included.
	schema := func(db *sql.DB) []string {
		GinkgoHelper()
		return query(db, `SELECT type, name, tbl_name, sql FROM sqlite_master
			ORDER BY type, name`)
	}
	// data is every row of every table, the recorded version included.
	data := func(db *sql.DB) map[string][]string {
		GinkgoHelper()
		out := map[string][]string{}
		for _, t := range query(db, `SELECT name FROM sqlite_master
			WHERE type = 'table'`) {
			name := strings.TrimPrefix(t, "name=")
			out[name] = query(db, "SELECT * FROM `"+name+"` ORDER BY 1")
		}
		return out
	}

	// reference is the seeded database with every file run in order.
	reference := func() *sql.DB {
		GinkgoHelper()
		db := open()
		migrateTo(db, upstream(), lastSharedVersion)
		seed(db)
		Expect(runMigrations(ctx, db, nil)).To(Succeed())
		return db
	}
	forkDatabase := func() *sql.DB {
		GinkgoHelper()
		db := open()
		migrateTo(db, upstream(), lastSharedVersion)
		seed(db)
		migrateTo(db, fork(), tmdbTVIdentityVersion)
		seedTMDBShow(db)
		return db
	}
	// officialDatabase is upstream's newest release, which never ran the
	// fork's file.
	officialDatabase := func() *sql.DB {
		GinkgoHelper()
		db := open()
		migrateTo(db, upstream(), lastSharedVersion)
		seed(db)
		latest, err := LatestSchemaVersion()
		Expect(err).NotTo(HaveOccurred())
		migrateTo(db, upstream(), latest)
		return db
	}
	expectForkUpgraded := func(db *sql.DB) {
		GinkgoHelper()
		want := reference()
		seedTMDBShow(want)
		Expect(schema(db)).To(Equal(schema(want)))
		Expect(data(db)).To(Equal(data(want)))
		Expect(query(db, "SELECT * FROM pragma_foreign_key_check")).To(BeEmpty())
	}

	It("gives an official database at any version the schema of a new one", func() {
		fresh := open()
		Expect(runMigrations(ctx, fresh, nil)).To(Succeed())
		wantSchema, wantData := schema(fresh), data(reference())

		src, err := iofs.New(upstream(), "migrations")
		Expect(err).NotTo(HaveOccurred())
		checked := 0
		for v := uint(lastSharedVersion); ; {
			By(fmt.Sprintf("upgrading from %d", v))
			db := open()
			migrateTo(db, upstream(), lastSharedVersion)
			seed(db)
			migrateTo(db, upstream(), v)
			Expect(runMigrations(ctx, db, nil)).To(Succeed())
			Expect(schema(db)).To(Equal(wantSchema))
			Expect(data(db)).To(Equal(wantData))
			Expect(query(db, "SELECT * FROM pragma_foreign_key_check")).To(BeEmpty())
			checked++
			next, err := src.Next(v)
			if errors.Is(err, fs.ErrNotExist) {
				break
			}
			Expect(err).NotTo(HaveOccurred())
			v = next
		}
		Expect(checked).To(BeNumerically(">=", 13))
	})

	It("runs the upstream files a database of this fork is already past", func() {
		db := forkDatabase()
		Expect(runMigrations(ctx, db, nil)).To(Succeed())
		expectForkUpgraded(db)

		By("changing nothing on the next boot")
		before := data(db)
		Expect(runMigrations(ctx, db, func(context.Context, uint) error {
			return errors.New("nothing to back up for")
		})).To(Succeed())
		Expect(data(db)).To(Equal(before))
	})

	// A table left in the way fails a file half way through its group, after
	// earlier files and statements already ran.
	DescribeTable("undoes a group that fails and runs it again on the next boot",
		func(build func() *sql.DB, blocker string, done func(*sql.DB)) {
			db := build()
			exec(db, "CREATE TABLE "+blocker+" (id integer)")
			wantSchema, wantData := schema(db), data(db)

			Expect(runMigrations(ctx, db, nil)).
				To(MatchError(ContainSubstring("late migration")))
			Expect(schema(db)).To(Equal(wantSchema))
			Expect(data(db)).To(Equal(wantData))

			exec(db, "DROP TABLE "+blocker)
			exec(db, "PRAGMA foreign_keys = on")
			Expect(runMigrations(ctx, db, nil)).To(Succeed())
			done(db)
		},
		Entry("upstream's files on a fork database", forkDatabase,
			"new_media_events", expectForkUpgraded),
		Entry("the fork's file on an official database", officialDatabase,
			"new_tv_shows", func(db *sql.DB) {
				want := reference()
				Expect(schema(db)).To(Equal(schema(want)))
				Expect(data(db)).To(Equal(data(want)))
			}),
	)

	It("continues after a stop between the late files and the rest", func() {
		db := forkDatabase()
		src, err := iofs.New(migrationsFS, "migrations")
		Expect(err).NotTo(HaveOccurred())
		late, err := missedMigrations(ctx, db, src, tmdbTVIdentityVersion)
		Expect(err).NotTo(HaveOccurred())
		Expect(late).To(HaveLen(1))
		exec(db, "PRAGMA foreign_keys = off")
		Expect(applyLateMigrations(ctx, db, src, late[0])).To(Succeed())
		exec(db, "PRAGMA foreign_keys = on")

		Expect(runMigrations(ctx, db, nil)).To(Succeed())
		expectForkUpgraded(db)
	})

	It(
		"backs up an official database whose only missing file is the fork's",
		func() {
			db := open()
			latest, err := LatestSchemaVersion()
			Expect(err).NotTo(HaveOccurred())
			migrateTo(db, upstream(), latest)
			before := schema(db)

			Expect(runMigrations(ctx, db, func(_ context.Context, from uint) error {
				Expect(from).To(Equal(latest))
				return errors.New("disk full")
			})).To(MatchError("disk full"))
			Expect(schema(db)).To(Equal(before))
		},
	)

	// The schema of a release this binary does not know may hold columns the
	// late files would drop. Both histories miss a group here, so either would
	// be rewritten.
	DescribeTable("refuses a version it does not carry and changes nothing",
		func(build func() *sql.DB, version uint) {
			db := build()
			exec(db, "ALTER TABLE tv_shows ADD COLUMN future_note text")
			exec(db, "UPDATE tv_shows SET future_note = 'kept'")
			exec(
				db,
				fmt.Sprintf("UPDATE schema_migrations SET version = %d", version),
			)
			wantSchema, wantData := schema(db), data(db)

			Expect(runMigrations(ctx, db, func(context.Context, uint) error {
				return errors.New("nothing to back up for")
			})).To(MatchError(ContainSubstring(
				"no migration found for version %d", version)))
			Expect(schema(db)).To(Equal(wantSchema))
			Expect(data(db)).To(Equal(wantData))
		},
		Entry("an official database of a newer release",
			officialDatabase, uint(99991231235959)),
		Entry("an official database between two known versions",
			officialDatabase, uint(tmdbTVIdentityVersion+1)),
		Entry("a fork database of a newer release",
			forkDatabase, uint(99991231235959)),
		Entry("a fork database between two known versions",
			forkDatabase, uint(tmdbTVIdentityVersion+1)),
		Entry("a fork database past the first group only",
			forkDatabase, uint(20261215000000)),
	)

	It("leaves an upgraded database that can go all the way down", func() {
		db := open()
		migrateTo(db, fork(), tmdbTVIdentityVersion)
		Expect(runMigrations(ctx, db, nil)).To(Succeed())
		migrateTo(db, migrationsFS, lastSharedVersion)

		want := open()
		migrateTo(want, upstream(), lastSharedVersion)
		tables := `SELECT m.name, c.name AS col, c.type, c."notnull"
			FROM sqlite_master m JOIN pragma_table_info(m.name) c
			WHERE m.type = 'table' ORDER BY 1, 2`
		Expect(query(db, tables)).To(Equal(query(want, tables)))
	})
})
