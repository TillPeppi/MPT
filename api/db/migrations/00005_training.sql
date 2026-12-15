-- Training: Plan-Struktur als JSONB, Trainingslogs und Sätze als Zeilen (Statistik, Plan-Vergleich, AI-Scan).

-- +goose Up

CREATE TABLE plans (
  id         text PRIMARY KEY DEFAULT new_id('pl'),
  member_id  text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
  title      text NOT NULL,
  status     text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'done')),
  start_date date NOT NULL,
  end_date   date,
  goal       text NOT NULL DEFAULT '',
  note       text NOT NULL DEFAULT '',
  -- PlanDay[]: [{id, name, exercises: [{id, group, name, sets, reps, tempo, rest, note?}]}]
  days       jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(days) = 'array'),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (end_date IS NULL OR end_date >= start_date)
);
CREATE TRIGGER plans_updated_at BEFORE UPDATE ON plans FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE INDEX plans_member_idx ON plans (member_id, start_date DESC);

-- Eine absolvierte Einheit eines Plan-Tages
CREATE TABLE training_logs (
  id         text PRIMARY KEY DEFAULT new_id('lg'),
  plan_id    text NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
  day_id     text NOT NULL,          -- PlanDay.id aus plans.days
  date       date NOT NULL,
  note       text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER training_logs_updated_at BEFORE UPDATE ON training_logs FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE INDEX training_logs_plan_idx ON training_logs (plan_id, date);

-- Ein Satz einer Übung. Nur ausgefüllte Werte sind gesetzt.
CREATE TABLE log_sets (
  log_id      text NOT NULL REFERENCES training_logs(id) ON DELETE CASCADE,
  exercise_id text NOT NULL,         -- Exercise.id aus plans.days
  set_no      smallint NOT NULL CHECK (set_no >= 1),
  reps        numeric(8,2),
  kg          numeric(8,2),
  sec         numeric(8,2),          -- Zeit in Sekunden (z. B. Plank)
  m           numeric(10,2),         -- Distanz in Metern
  kcal        numeric(8,2),
  PRIMARY KEY (log_id, exercise_id, set_no)
);
CREATE INDEX log_sets_exercise_idx ON log_sets (exercise_id);

-- +goose Down
DROP TABLE log_sets;
DROP TABLE training_logs;
DROP TABLE plans;
