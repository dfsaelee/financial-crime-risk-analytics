CREATE TABLE IF NOT EXISTS replay_runs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    source_sha256 text NOT NULL,
    day date NOT NULL,
    input_sha256 text NOT NULL,
    model_version text NOT NULL,
    model_sha256 text NOT NULL,
    policy jsonb NOT NULL,
    transaction_count integer NOT NULL CHECK (transaction_count > 0),
    review_count integer NOT NULL CHECK (review_count BETWEEN 1 AND 100),
    peak_bytes bigint NOT NULL,
    status text NOT NULL CHECK (status = 'completed'),
    started_at timestamptz NOT NULL,
    completed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (source_sha256, day),
    UNIQUE (id, source_sha256)
);

CREATE TABLE IF NOT EXISTS alerts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_id bigint NOT NULL,
    source_row bigint NOT NULL CHECK (source_row >= 0),
    rank integer NOT NULL CHECK (rank BETWEEN 1 AND 100),
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open','reviewed','dismissed','escalated')),
    context jsonb NOT NULL,
    score double precision NOT NULL CHECK (score BETWEEN 0 AND 1),
    event_time timestamp NOT NULL,
    sender text NOT NULL,
    recipient text NOT NULL,
    currency text NOT NULL,
    amount bigint NOT NULL CHECK (amount >= 0),
    received bigint NOT NULL CHECK (received >= 0),
    receiving_currency text NOT NULL,
    format text NOT NULL,
    UNIQUE (run_id, rank),
    UNIQUE (run_id, source_row),
    FOREIGN KEY (run_id) REFERENCES replay_runs(id)
);

CREATE TABLE IF NOT EXISTS decisions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    alert_id bigint NOT NULL REFERENCES alerts(id),
    action text NOT NULL CHECK (action IN ('review','dismiss','escalate')),
    note text NOT NULL CHECK (length(btrim(note)) BETWEEN 1 AND 2000),
    actor text NOT NULL,
    decided_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (alert_id, action)
);

CREATE TABLE IF NOT EXISTS processed_row_blocks (
    source_sha256 text NOT NULL,
    block_id bigint NOT NULL CHECK (block_id >= 0),
    bits bytea NOT NULL CHECK (octet_length(bits) = 512),
    PRIMARY KEY (source_sha256, block_id)
);
