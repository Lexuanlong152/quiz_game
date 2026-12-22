package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"goapp/internal/quiz"
)

// QuizRepository là quiz.Repository lưu trong PostgreSQL.
type QuizRepository struct {
	db *pgxpool.Pool
}

var _ quiz.Repository = (*QuizRepository)(nil)

// NewQuizRepository tạo repository dùng pool cho trước.
func NewQuizRepository(db *pgxpool.Pool) *QuizRepository {
	return &QuizRepository{db: db}
}

// ---- Bộ câu hỏi ----

const selectSet = `
	SELECT s.id, s.title, s.description, s.created_at, s.updated_at,
	       (SELECT count(*) FROM questions q WHERE q.quiz_set_id = s.id)
	FROM quiz_sets s`

func scanSet(row pgx.Row) (quiz.Set, error) {
	var s quiz.Set
	err := row.Scan(&s.ID, &s.Title, &s.Description, &s.CreatedAt, &s.UpdatedAt, &s.QuestionCount)
	return s, err
}

func (r *QuizRepository) ListSets(ctx context.Context) ([]quiz.Set, error) {
	rows, err := r.db.Query(ctx, selectSet+` ORDER BY s.id`)
	if err != nil {
		return nil, err
	}
	sets, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (quiz.Set, error) {
		return scanSet(row)
	})
	if err != nil {
		return nil, err
	}
	if sets == nil {
		sets = []quiz.Set{} // để JSON ra [] thay vì null
	}
	return sets, nil
}

func (r *QuizRepository) GetSet(ctx context.Context, id int64) (quiz.Set, error) {
	s, err := scanSet(r.db.QueryRow(ctx, selectSet+` WHERE s.id = $1`, id))
	return s, notFound(err)
}

func (r *QuizRepository) CreateSet(ctx context.Context, s quiz.Set) (quiz.Set, error) {
	err := r.db.QueryRow(ctx, `
		INSERT INTO quiz_sets (title, description)
		VALUES ($1, $2)
		RETURNING id, created_at, updated_at`,
		s.Title, s.Description,
	).Scan(&s.ID, &s.CreatedAt, &s.UpdatedAt)
	return s, err
}

func (r *QuizRepository) UpdateSet(ctx context.Context, s quiz.Set) (quiz.Set, error) {
	err := r.db.QueryRow(ctx, `
		UPDATE quiz_sets SET title = $2, description = $3, updated_at = now()
		WHERE id = $1
		RETURNING created_at, updated_at`,
		s.ID, s.Title, s.Description,
	).Scan(&s.CreatedAt, &s.UpdatedAt)
	return s, notFound(err)
}

func (r *QuizRepository) DeleteSet(ctx context.Context, id int64) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM quiz_sets WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return quiz.ErrNotFound
	}
	return nil
}

// ImportSet chèn bộ câu hỏi và mọi câu hỏi trong cùng một transaction.
func (r *QuizRepository) ImportSet(ctx context.Context, s quiz.Set, qs []quiz.Question) (quiz.Set, error) {
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO quiz_sets (title, description)
			VALUES ($1, $2)
			RETURNING id, created_at, updated_at`,
			s.Title, s.Description,
		).Scan(&s.ID, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return err
		}

		// Batch gửi tất cả câu INSERT trong một lần đi-về tới database.
		batch := &pgx.Batch{}
		for i, q := range qs {
			batch.Queue(`
				INSERT INTO questions (quiz_set_id, text, choices, answer, time_limit, position)
				VALUES ($1, $2, $3, $4, $5, $6)`,
				s.ID, q.Text, q.Choices, q.Answer, q.TimeLimit, i+1)
		}
		return tx.SendBatch(ctx, batch).Close()
	})
	if err != nil {
		return quiz.Set{}, err
	}
	s.QuestionCount = len(qs)
	return s, nil
}

// ---- Câu hỏi ----

const selectQuestion = `
	SELECT id, quiz_set_id, text, choices, answer, time_limit, position, created_at, updated_at
	FROM questions`

func scanQuestion(row pgx.Row) (quiz.Question, error) {
	var q quiz.Question
	err := row.Scan(&q.ID, &q.SetID, &q.Text, &q.Choices, &q.Answer,
		&q.TimeLimit, &q.Position, &q.CreatedAt, &q.UpdatedAt)
	return q, err
}

func (r *QuizRepository) ListQuestions(ctx context.Context, setID int64) ([]quiz.Question, error) {
	return r.queryQuestions(ctx, selectQuestion+` WHERE quiz_set_id = $1 ORDER BY position, id`, setID)
}

func (r *QuizRepository) ListAllQuestions(ctx context.Context) ([]quiz.Question, error) {
	return r.queryQuestions(ctx, selectQuestion+` ORDER BY quiz_set_id, position, id`)
}

func (r *QuizRepository) queryQuestions(ctx context.Context, sql string, args ...any) ([]quiz.Question, error) {
	rows, err := r.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	qs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (quiz.Question, error) {
		return scanQuestion(row)
	})
	if err != nil {
		return nil, err
	}
	if qs == nil {
		qs = []quiz.Question{}
	}
	return qs, nil
}

func (r *QuizRepository) GetQuestion(ctx context.Context, id int64) (quiz.Question, error) {
	q, err := scanQuestion(r.db.QueryRow(ctx, selectQuestion+` WHERE id = $1`, id))
	return q, notFound(err)
}

// CreateQuestion thêm câu hỏi vào cuối bộ (position = vị trí lớn nhất + 1).
func (r *QuizRepository) CreateQuestion(ctx context.Context, q quiz.Question) (quiz.Question, error) {
	err := r.db.QueryRow(ctx, `
		INSERT INTO questions (quiz_set_id, text, choices, answer, time_limit, position)
		VALUES ($1, $2, $3, $4, $5,
		        (SELECT COALESCE(MAX(position), 0) + 1 FROM questions WHERE quiz_set_id = $1))
		RETURNING id, position, created_at, updated_at`,
		q.SetID, q.Text, q.Choices, q.Answer, q.TimeLimit,
	).Scan(&q.ID, &q.Position, &q.CreatedAt, &q.UpdatedAt)

	// Bộ câu hỏi không tồn tại thì khoá ngoại (foreign key) báo lỗi: đổi thành 404.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // foreign_key_violation
		return quiz.Question{}, quiz.ErrNotFound
	}
	return q, err
}

func (r *QuizRepository) UpdateQuestion(ctx context.Context, q quiz.Question) (quiz.Question, error) {
	err := r.db.QueryRow(ctx, `
		UPDATE questions
		SET text = $2, choices = $3, answer = $4, time_limit = $5, updated_at = now()
		WHERE id = $1
		RETURNING updated_at`,
		q.ID, q.Text, q.Choices, q.Answer, q.TimeLimit,
	).Scan(&q.UpdatedAt)
	return q, notFound(err)
}

func (r *QuizRepository) DeleteQuestion(ctx context.Context, id int64) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM questions WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return quiz.ErrNotFound
	}
	return nil
}

// notFound đổi lỗi "không có dòng nào" của pgx thành lỗi nghiệp vụ quiz.ErrNotFound,
// để tầng trên không phải biết gì về pgx.
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return quiz.ErrNotFound
	}
	return err
}
