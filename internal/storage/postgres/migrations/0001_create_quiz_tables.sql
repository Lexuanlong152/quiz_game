-- Bộ câu hỏi
CREATE TABLE quiz_sets (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    title       TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Câu hỏi trắc nghiệm. Xoá bộ câu hỏi thì các câu hỏi bên trong bị xoá theo.
CREATE TABLE questions (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    quiz_set_id BIGINT      NOT NULL REFERENCES quiz_sets (id) ON DELETE CASCADE,
    text        TEXT        NOT NULL,
    choices     TEXT[]      NOT NULL,
    answer      INT         NOT NULL,
    time_limit  INT         NOT NULL DEFAULT 15,
    position    INT         NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),

    -- Lớp bảo vệ cuối ở tầng database, phòng khi code bỏ sót kiểm tra.
    CONSTRAINT questions_choices_count CHECK (cardinality(choices) BETWEEN 2 AND 4),
    CONSTRAINT questions_answer_range  CHECK (answer >= 0 AND answer < cardinality(choices)),
    CONSTRAINT questions_time_limit    CHECK (time_limit BETWEEN 5 AND 120)
);

CREATE INDEX questions_quiz_set_id_position_idx ON questions (quiz_set_id, position);
