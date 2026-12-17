package repository

import (
	"context"
	"database/sql"
	"testing"
	"testing/fstest"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestAnnouncementPreviewMigration(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	migration, err := migrations.FS.ReadFile(announcementPreviewMigration)
	require.NoError(t, err)
	prepareMigrationsBootstrapExpectations(mock)
	mock.ExpectQuery("SELECT checksum FROM schema_migrations").WithArgs(announcementPreviewMigration).WillReturnError(sql.ErrNoRows)
	mock.ExpectBegin()
	mock.ExpectExec("ALTER TABLE announcements").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT id, content FROM announcements").WillReturnRows(
		sqlmock.NewRows([]string{"id", "content"}).
			AddRow(1, "# 旧公告\n\n![图片](/a.jpg)").
			AddRow(2, "无图公告"),
	).RowsWillBeClosed()
	mock.ExpectExec("UPDATE announcements").WithArgs("/a.jpg", "旧公告", 1).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE announcements").WithArgs("", "无图公告", 2).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO schema_migrations").WithArgs(announcementPreviewMigration, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectExec("SELECT pg_advisory_unlock").WithArgs(migrationsAdvisoryLockID).WillReturnResult(sqlmock.NewResult(0, 1))
	fsys := fstest.MapFS{announcementPreviewMigration: {Data: migration}}
	require.NoError(t, applyMigrationsFS(context.Background(), db, fsys))
	require.NoError(t, mock.ExpectationsWereMet())
}
