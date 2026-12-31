package service

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	"github.com/google/uuid"
)

var errCatalogLease = errors.New("本次更新已失效")

// A bucket's expiration policy takes precedence over our local retention setting.
func checkInstallerLifetime(ctx context.Context, client *s3.Client, j r2Job) error {
	life, err := client.GetBucketLifecycleConfiguration(ctx, &s3.GetBucketLifecycleConfigurationInput{Bucket: &j.bucket})
	if err != nil {
		var api smithy.APIError
		if errors.As(err, &api) && api.ErrorCode() == "NoSuchLifecycleConfiguration" {
			return nil
		}
		return errors.New("无法读取 R2 桶的过期规则")
	}
	for _, rule := range life.Rules {
		if rule.Status != "Enabled" || rule.Expiration == nil {
			continue
		}
		prefix := aws.ToString(rule.Prefix)
		if rule.Filter != nil {
			prefix = aws.ToString(rule.Filter.Prefix)
			if rule.Filter.And != nil {
				prefix = aws.ToString(rule.Filter.And.Prefix)
			}
		}
		if strings.HasPrefix(j.key, prefix) {
			return errors.New("R2 桶的过期规则会删除安装包")
		}
	}
	return nil
}

func (s *AppCatalogService) mirrorAsset(ctx context.Context, key, lease string, a catalogAsset, old catalogFile) (catalogFile, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	var f catalogFile
	resp, err := s.catalogRequest(ctx, http.MethodGet, a.URL, a.ETag)
	if err != nil {
		return f, err
	}
	defer resp.Body.Close()
	size := resp.ContentLength
	if size < 0 {
		size = a.Size
	}
	if size <= 0 || size > 5_000_000_000 || a.Size > 0 && size != a.Size {
		return f, errors.New("安装包大小异常或超过 5 GB")
	}
	name := path.Base(strings.ReplaceAll(a.Name, "\\", "/"))
	if !installerName.MatchString(name) || strings.ContainsAny(name, "\r\n") {
		return f, errors.New("无效的安装包名称")
	}
	id := uuid.NewString()
	j := r2Job{id: id, owner: "app:" + key, key: "app-catalog/" + id + "/" + name, size: size, expires: time.Now().Add(35 * time.Minute)}
	r2 := s.r2
	settings, err := r2.Settings(ctx)
	if err != nil {
		return f, errR2Config
	}
	if err = r2.reserve(ctx, &j, R2UploadRequest{}, nil, settings, nil); err != nil {
		return f, err
	}
	// Failed or interrupted attempts remain unpublished. Only unfinished rows are
	// eligible for staging cleanup, including when the SQL commit result was lost.
	published := false
	defer func() {
		if !published {
			cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			_, _ = r2.db.ExecContext(cleanup, "UPDATE r2_uploads SET expires_at=now() WHERE id=$1 AND finished_at IS NULL", j.id)
		}
	}()
	client, _, err := r2.storage(ctx, j)
	if err != nil {
		return f, err
	}
	if err = checkInstallerLifetime(ctx, client, j); err != nil {
		return f, err
	}
	tmp, err := os.CreateTemp("", "app-installer-*")
	if err != nil {
		return f, errors.New("无法创建临时文件")
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	sha, sum := sha256.New(), md5.New()
	n, err := io.Copy(io.MultiWriter(tmp, sha, sum), io.LimitReader(resp.Body, size+1))
	if err != nil || n != size {
		return f, errors.New("安装包下载不完整")
	}
	if a.Digest != "" && !strings.EqualFold(a.Digest, fmt.Sprintf("sha256:%x", sha.Sum(nil))) {
		return f, errors.New("安装包 SHA-256 校验失败")
	}
	if !validInstaller(tmp, name, size) {
		return f, errors.New("文件格式与安装包不符")
	}
	if _, err = tmp.Seek(0, io.SeekStart); err != nil {
		return f, err
	}
	object, err := client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &j.bucket, Key: &j.key, Body: tmp, ContentLength: &size, ContentType: aws.String("application/octet-stream"),
		ContentDisposition: aws.String(mime.FormatMediaType("attachment", map[string]string{"filename": name})),
		ContentMD5:         aws.String(base64.StdEncoding.EncodeToString(sum.Sum(nil))),
	}, func(o *s3.Options) {
		transport := *r2.client
		transport.Timeout = 15 * time.Minute
		o.HTTPClient = &transport
	})
	if err != nil {
		return f, errR2Transfer
	}
	head, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &j.bucket, Key: &j.key, IfMatch: object.ETag})
	if err != nil || aws.ToInt64(head.ContentLength) != size || aws.ToString(head.ETag) != aws.ToString(object.ETag) {
		return f, errors.New("R2 安装包校验失败")
	}
	f = catalogFile{UploadID: id, Revision: a.Revision, Label: a.Label, Version: a.Version, Size: size}
	if err = s.publishAsset(ctx, key, lease, a.Slot, f, old.UploadID); err != nil {
		return catalogFile{}, err
	}
	published = true
	return f, nil
}

func validInstaller(file *os.File, name string, size int64) bool {
	magic := map[string]string{
		".exe": "MZ", ".msi": "\xd0\xcf\x11\xe0", ".msix": "PK\x03\x04", ".msixbundle": "PK\x03\x04", ".zip": "PK\x03\x04", ".apk": "PK\x03\x04",
		".deb": "!<arch>\n", ".appimage": "\x7fELF", ".rpm": "\xed\xab\xee\xdb", ".pkg": "xar!", ".gz": "\x1f\x8b", ".xz": "\xfd7zXZ", ".7z": "7z\xbc\xaf\x27\x1c",
	}
	ext := strings.ToLower(path.Ext(name))
	want, offset := magic[ext], int64(0)
	if ext == ".dmg" {
		want, offset = "koly", size-512
	}
	buf := make([]byte, len(want))
	_, err := file.ReadAt(buf, offset)
	return want != "" && err == nil && string(buf) == want
}

// The new reference, permanent retention, and old object's deletion request
// become visible together. No database transaction spans network I/O.
func (s *AppCatalogService) publishAsset(ctx context.Context, key, lease, slot string, f catalogFile, previous string) error {
	tx, err := s.r2.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE app_catalog_updates SET files=jsonb_set(files,ARRAY[$3::text],$4::jsonb),lease_until=now()+interval '40 minutes'
 WHERE source_key=$1 AND lease_id=$2 AND lease_until>now() AND COALESCE(files->$3::text->>'UploadID','')=$5`, key, lease, slot, string(raw), previous)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errCatalogLease
	}
	res, err = tx.ExecContext(ctx, `UPDATE r2_uploads SET finished_at=now(),delete_at=NULL WHERE id=$1 AND owner_id=$2 AND finished_at IS NULL AND retry_at IS NULL AND expires_at>now()`, f.UploadID, "app:"+key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errCatalogLease
	}
	if previous != "" {
		if _, err = tx.ExecContext(ctx, `UPDATE r2_uploads SET delete_at=now() WHERE id=$1 AND owner_id=$2 AND finished_at IS NOT NULL`, previous, "app:"+key); err != nil {
			return err
		}
	}
	return tx.Commit()
}
