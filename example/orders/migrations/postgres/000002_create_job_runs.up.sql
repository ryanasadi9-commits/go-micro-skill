-- One row per periodic job. A replica runs the job only if it can move
-- started_at forward by the job's period.
CREATE TABLE job_runs (
    name       text        NOT NULL,
    started_at timestamptz NOT NULL,
    CONSTRAINT job_runs_pk PRIMARY KEY (name)
);
