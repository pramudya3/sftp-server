package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"strings"
	"time"

	"github.com/pramudya3/sftp-server/internal/config"

	"github.com/aws/aws-sdk-go-v2/aws"
	awscfg "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/pkg/sftp"
)

// S3Handler implements sftp.Handlers interface backed by AWS S3.
type S3Handler struct {
	client *s3.Client
	bucket string
	prefix string
}

// NewS3Handler creates a new S3Handler.
// cfg: Application configuration.
// prefix: The user-specific prefix (directory) in the bucket.
func NewS3Handler(cfg *config.Config, prefix string) (*S3Handler, error) {
	awsCfg, err := awscfg.LoadDefaultConfig(context.TODO(),
		awscfg.WithRegion(cfg.AWSDefaultRegion),
		awscfg.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			cfg.AWSAccessKeyID,
			cfg.AWSSecretAccessKey,
			"",
		)),
	)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}

	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.UsePathStyle = cfg.AWSUsePathStyleEndpoint == "true"
	})

	// Ensure prefix doesn't start with / but ends with /
	cleanPrefix := strings.TrimPrefix(prefix, "/")
	cleanPrefix = strings.TrimPrefix(cleanPrefix, ".")
	if cleanPrefix != "" && !strings.HasSuffix(cleanPrefix, "/") {
		cleanPrefix += "/"
	}

	return &S3Handler{
		client: client,
		bucket: cfg.AWSBucket,
		prefix: cleanPrefix,
	}, nil
}

// --- Generic File Operations for SFTP ---

func (h *S3Handler) Stat(p string) (os.FileInfo, error) {
	key := h.resolveKey(p)

	// Check if root
	if key == "" || key == "." {
		return &fileInfo{name: "/", isDir: true, modTime: time.Now()}, nil
	}

	ctx := context.TODO()

	// 1. Try as exact key
	head, err := h.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(h.bucket),
		Key:    aws.String(key),
	})
	if err == nil {
		// It exists. Is it a dir?
		// S3 doesn't have native "dir". Logic:
		// - If ends in "/", it is dir (but resolveKey strips it usually, unless passed raw)
		// - If size 0 and content-type is directory-ish (we don't check CT yet but we can check size)
		// But usually `mkdir` makes `key/`.
		// If we are here, we found `key` without trailing slash. It's likely a file.
		return &fileInfo{
			name:    path.Base(p),
			size:    *head.ContentLength,
			modTime: *head.LastModified,
			isDir:   false,
		}, nil
	}

	// 2. Try as explicit directory (key + "/")
	// 'mkdir' creates "folder/" object.
	dirKey := key + "/"
	headDir, err := h.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(h.bucket),
		Key:    aws.String(dirKey),
	})
	if err == nil {
		return &fileInfo{
			name:    path.Base(p),
			size:    *headDir.ContentLength,
			modTime: *headDir.LastModified,
			isDir:   true,
		}, nil
	}

	// 3. Try as virtual directory (prefix)
	// If files "folder/a.txt" exists, "folder" is a dir.
	list, err := h.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket:  aws.String(h.bucket),
		Prefix:  aws.String(dirKey),
		MaxKeys: aws.Int32(1),
	})
	if err == nil && (len(list.Contents) > 0 || len(list.CommonPrefixes) > 0) {
		return &fileInfo{name: path.Base(p), isDir: true, modTime: time.Now()}, nil
	}

	return nil, os.ErrNotExist
}

func (h *S3Handler) List(p string) ([]os.FileInfo, error) {
	key := h.resolveKey(p)
	if key != "" && !strings.HasSuffix(key, "/") {
		key += "/"
	}
	if key == "." {
		key = ""
	}

	input := &s3.ListObjectsV2Input{
		Bucket:    aws.String(h.bucket),
		Prefix:    aws.String(key),
		Delimiter: aws.String("/"),
	}

	output, err := h.client.ListObjectsV2(context.TODO(), input)
	if err != nil {
		return nil, err
	}

	// Add dot entries
	files := []os.FileInfo{
		&fileInfo{name: ".", isDir: true, modTime: time.Now()},
	}
	if p != "/" && p != "." && p != "" {
		files = append(files, &fileInfo{name: "..", isDir: true, modTime: time.Now()})
	}

	for _, prefix := range output.CommonPrefixes {
		name := strings.TrimPrefix(*prefix.Prefix, key)
		name = strings.TrimSuffix(name, "/")
		if name == "" {
			continue
		}
		files = append(files, &fileInfo{name: name, isDir: true, modTime: time.Now()})
	}
	for _, obj := range output.Contents {
		name := strings.TrimPrefix(*obj.Key, key)
		if name == "" {
			continue
		}
		files = append(files, &fileInfo{
			name:    name,
			size:    *obj.Size,
			modTime: *obj.LastModified,
			isDir:   strings.HasSuffix(*obj.Key, "/"),
		})
	}
	return files, nil
}

func (h *S3Handler) Read(p string) (io.ReadCloser, error) {
	key := h.resolveKey(p)
	out, err := h.client.GetObject(context.TODO(), &s3.GetObjectInput{
		Bucket: aws.String(h.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, err
	}
	return out.Body, nil
}

func (h *S3Handler) Write(p string, r io.Reader) error {
	key := h.resolveKey(p)

	// If it's a seekable file, we can get size, but if it's a stream we might need to buffer
	// PutObject accepts io.Reader.
	_, err := h.client.PutObject(context.TODO(), &s3.PutObjectInput{
		Bucket: aws.String(h.bucket),
		Key:    aws.String(key),
		Body:   r,
	})
	return err
}

func (h *S3Handler) Delete(p string, isDir bool) error {
	info, err := h.Stat(p)
	if err != nil {
		return err
	}

	if isDir && !info.IsDir() {
		return fmt.Errorf("rmdir: %s: Not a directory", p)
	}
	if !isDir && info.IsDir() {
		return fmt.Errorf("rm: %s: Is a directory", p)
	}

	key := h.resolveKey(p)
	if isDir {
		if !strings.HasSuffix(key, "/") {
			key += "/"
		}
		// Optional: Check if directory is empty
		list, err := h.client.ListObjectsV2(context.TODO(), &s3.ListObjectsV2Input{
			Bucket:  aws.String(h.bucket),
			Prefix:  aws.String(key),
			MaxKeys: aws.Int32(2), // 1 is the dir itself, any more means not empty
		})
		if err == nil && len(list.Contents) > 1 {
			return fmt.Errorf("rmdir: %s: Directory not empty", p)
		}
	}

	log.Printf("Deleting S3 key: %s (isDir: %v)", key, isDir)
	_, err = h.client.DeleteObject(context.TODO(), &s3.DeleteObjectInput{
		Bucket: aws.String(h.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		log.Printf("Delete failed for %s: %v", key, err)
	}
	return err
}

func (h *S3Handler) Copy(src, dst string, isDir bool) error {
	srcKey := h.resolveKey(src)
	dstKey := h.resolveKey(dst)
	if isDir {
		if !strings.HasSuffix(srcKey, "/") {
			srcKey += "/"
		}
		if !strings.HasSuffix(dstKey, "/") {
			dstKey += "/"
		}
	}

	// S3 Copy Source must be URL encoded
	source := fmt.Sprintf("%s/%s", h.bucket, srcKey)
	// Minimal URL encoding for safety if bucket/keys have special chars (omitted for brevity in clone)

	_, err := h.client.CopyObject(context.TODO(), &s3.CopyObjectInput{
		Bucket:     aws.String(h.bucket),
		CopySource: aws.String(source),
		Key:        aws.String(dstKey),
	})
	return err
}

func (h *S3Handler) Move(src, dst string) error {
	info, err := h.Stat(src)
	if err != nil {
		return err
	}
	if err := h.Copy(src, dst, info.IsDir()); err != nil {
		return err
	}
	return h.Delete(src, info.IsDir())
}

func (h *S3Handler) Mkdir(p string) error {
	key := h.resolveKey(p)
	if !strings.HasSuffix(key, "/") {
		key += "/"
	}
	_, err := h.client.PutObject(context.TODO(), &s3.PutObjectInput{
		Bucket: aws.String(h.bucket),
		Key:    aws.String(key),
	})
	return err
}

// --- Interface Implementations ---

// resolveKey converts an SFTP path to an S3 key, ensuring it respects the user's prefix.
func (h *S3Handler) resolveKey(p string) string {
	cleanPath := strings.TrimPrefix(p, "/")
	return path.Join(h.prefix, cleanPath)
}

// Filelist lists files in the directory.
func (h *S3Handler) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	switch r.Method {
	case "List", "ReadDir":
		files, err := h.List(r.Filepath)
		if err != nil {
			return nil, err
		}
		return listerAt(files), nil
	case "Stat", "Lstat":
		return h.Lstat(r)
	case "Readlink":
		return nil, sftp.ErrSSHFxOpUnsupported
	}
	return nil, sftp.ErrSSHFxOpUnsupported
}

// Filewrite handles file upload.
func (h *S3Handler) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	// S3 does not support random write access.
	// We buffer the upload to a temporary file and upload it to S3 on close.
	return &s3FileWriter{
		handler: h,
		key:     h.resolveKey(r.Filepath),
		tmpPath: path.Join(os.TempDir(), "sftp-"+path.Base(r.Filepath)),
	}, nil
}

// Fileread handles file download.
func (h *S3Handler) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	return &s3FileReader{
		handler: h,
		key:     h.resolveKey(r.Filepath),
	}, nil
}

func (h *S3Handler) Lstat(r *sftp.Request) (sftp.ListerAt, error) {
	fi, err := h.Stat(r.Filepath)
	if err != nil {
		return nil, err
	}
	return listerAt([]os.FileInfo{fi}), nil
}

// Filecmd handles generic commands like Remove, Rename, Mkdir.
func (h *S3Handler) Filecmd(r *sftp.Request) error {
	log.Printf("SFTP Command: %s %s", r.Method, r.Filepath)
	var err error
	switch r.Method {
	case "Setstat":
		return nil // S3 doesn't typically let you set these stats

	case "Rename":
		err = h.Move(r.Filepath, r.Target)

	case "Rmdir":
		err = h.Delete(r.Filepath, true)

	case "Remove":
		err = h.Delete(r.Filepath, false)

	case "Mkdir":
		err = h.Mkdir(r.Filepath)

	case "Symlink":
		err = sftp.ErrSSHFxOpUnsupported
	}
	if err != nil {
		log.Printf("SFTP Command %s %s failed: %v", r.Method, r.Filepath, err)
	}
	return err
}

// --- Helper Types ---

// fileInfo implements os.FileInfo
type fileInfo struct {
	name    string
	size    int64
	modTime time.Time
	isDir   bool
}

func (f *fileInfo) Name() string { return f.name }
func (f *fileInfo) Size() int64  { return f.size }
func (f *fileInfo) Mode() os.FileMode {
	if f.isDir {
		return os.ModeDir | 0755
	}
	return 0644
}
func (f *fileInfo) ModTime() time.Time { return f.modTime }
func (f *fileInfo) IsDir() bool        { return f.isDir }
func (f *fileInfo) Sys() interface{}   { return nil }

// listerAt implements sftp.ListerAt
type listerAt []os.FileInfo

func (l listerAt) ListAt(ls []os.FileInfo, offset int64) (int, error) {
	if offset >= int64(len(l)) {
		return 0, io.EOF
	}
	n := copy(ls, l[offset:])
	if n < len(ls) {
		return n, io.EOF
	}
	return n, nil
}

// s3FileWriter buffers writes to a temp file and uploads to S3 on Close.
type s3FileWriter struct {
	handler *S3Handler
	key     string
	tmpPath string
	file    *os.File
}

func (w *s3FileWriter) WriteAt(p []byte, off int64) (n int, err error) {
	if w.file == nil {
		f, err := os.Create(w.tmpPath)
		if err != nil {
			return 0, err
		}
		w.file = f
	}
	return w.file.WriteAt(p, off)
}

func (w *s3FileWriter) Close() error {
	if w.file == nil {
		return nil
	}
	w.file.Close()

	// Upload
	f, err := os.Open(w.tmpPath)
	if err != nil {
		return err
	}
	defer f.Close()
	defer os.Remove(w.tmpPath)

	_, err = w.handler.client.PutObject(context.TODO(), &s3.PutObjectInput{
		Bucket: aws.String(w.handler.bucket),
		Key:    aws.String(w.key),
		Body:   f,
	})
	return err
}

// s3FileReader reads from S3 using Range headers.
type s3FileReader struct {
	handler *S3Handler
	key     string
}

func (r *s3FileReader) ReadAt(p []byte, off int64) (n int, err error) {
	rangeHeader := fmt.Sprintf("bytes=%d-%d", off, off+int64(len(p))-1)
	output, err := r.handler.client.GetObject(context.TODO(), &s3.GetObjectInput{
		Bucket: aws.String(r.handler.bucket),
		Key:    aws.String(r.key),
		Range:  aws.String(rangeHeader),
	})
	if err != nil {
		var apiErr interface{ ErrorCode() string }
		if errors.As(err, &apiErr) && (apiErr.ErrorCode() == "InvalidRange" || apiErr.ErrorCode() == "NoSuchKey") {
			return 0, io.EOF
		}
		return 0, err
	}
	defer output.Body.Close()

	n, err = io.ReadFull(output.Body, p)
	if err == io.ErrUnexpectedEOF {
		return n, io.EOF
	}
	return n, err
}
