CREATE TYPE event_state AS ENUM ('scheduled', 'finished');
CREATE TABLE events (
    id bigint PRIMARY KEY,
    state event_state NOT NULL,
    opens_on date NOT NULL,
    label varchar(32) NOT NULL,
    starts_at timestamp NOT NULL,
    active boolean NOT NULL,
    priority smallint NOT NULL,
    score float8 NOT NULL,
    recorded_at timestamptz NOT NULL,
    external_id uuid NOT NULL,
    description text NOT NULL
);
