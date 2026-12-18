// Package seed nạp các bộ câu hỏi mẫu (giống `php artisan db:seed`).
package seed

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"

	"goapp/internal/quiz"
)

// Các file JSON trong thư mục data được nhúng vào file thực thi.
//
//go:embed data/*.json
var dataFS embed.FS

// SetFile là một bộ câu hỏi mẫu đọc từ file JSON.
type SetFile struct {
	File        string               `json:"-"` // tên file, để báo lỗi cho dễ tìm
	Title       string               `json:"title"`
	Description string               `json:"description"`
	Questions   []quiz.QuestionInput `json:"questions"`
}

// Run nạp các bộ câu hỏi mẫu, chạy lại nhiều lần cũng không bị nhân đôi dữ liệu:
//   - bộ chưa có (so theo tên) thì tạo mới cùng toàn bộ câu hỏi;
//   - bộ đã có thì chỉ thêm những câu chưa có (so theo nội dung câu hỏi).
//
// Seed chỉ thêm, không bao giờ sửa hay xoá: câu hỏi bạn đã sửa/xoá qua API vẫn giữ nguyên.
// (Riêng câu bạn đã xoá mà vẫn còn trong file mẫu thì lần seed sau sẽ được thêm lại.)
func Run(ctx context.Context, svc *quiz.Service, log *slog.Logger) error {
	files, err := Load()
	if err != nil {
		return err
	}

	existing, err := svc.ListSets(ctx)
	if err != nil {
		return err
	}
	ids := make(map[string]int64, len(existing))
	for _, s := range existing {
		ids[s.Title] = s.ID
	}

	for _, f := range files {
		id, found := ids[f.Title]
		if !found {
			set, err := svc.ImportSet(ctx, quiz.SetInput{Title: f.Title, Description: f.Description}, f.Questions)
			if err != nil {
				return fmt.Errorf("%s: %w", f.File, err)
			}
			log.Info("seeded", "title", set.Title, "id", set.ID, "questions", set.QuestionCount)
			continue
		}

		added, err := addMissing(ctx, svc, id, f.Questions)
		if err != nil {
			return fmt.Errorf("%s: %w", f.File, err)
		}
		if added > 0 {
			log.Info("seed added new questions", "title", f.Title, "id", id, "added", added)
		} else {
			log.Info("seed skipped, up to date", "title", f.Title)
		}
	}
	return nil
}

// addMissing thêm vào bộ setID những câu hỏi chưa có, trả về số câu đã thêm.
func addMissing(ctx context.Context, svc *quiz.Service, setID int64, questions []quiz.QuestionInput) (int, error) {
	current, err := svc.ListQuestions(ctx, setID)
	if err != nil {
		return 0, err
	}
	have := make(map[string]bool, len(current))
	for _, q := range current {
		have[q.Text] = true
	}
	added := 0
	for _, q := range questions {
		if have[q.Text] {
			continue
		}
		if _, err := svc.CreateQuestion(ctx, setID, q); err != nil {
			return added, fmt.Errorf("question %q: %w", q.Text, err)
		}
		added++
	}
	return added, nil
}

// Load đọc tất cả bộ câu hỏi mẫu, theo thứ tự tên file.
func Load() ([]SetFile, error) {
	paths, err := fs.Glob(dataFS, "data/*.json")
	if err != nil {
		return nil, err
	}
	sets := make([]SetFile, 0, len(paths))
	for _, p := range paths {
		b, err := dataFS.ReadFile(p)
		if err != nil {
			return nil, err
		}
		f := SetFile{File: p}
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields() // gõ sai tên trường (ví dụ "answers") thì báo lỗi ngay
		if err := dec.Decode(&f); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		sets = append(sets, f)
	}
	return sets, nil
}
