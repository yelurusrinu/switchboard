CREATE TABLE IF NOT EXISTS allowed_emails (
	email text PRIMARY KEY,
	role text NOT NULL DEFAULT 'member',
	added_at timestamptz DEFAULT now()
);

CREATE TABLE IF NOT EXISTS accounts (
	google_sub text PRIMARY KEY,
	email text NOT NULL,
	name text,
	first_seen timestamptz,
	last_seen timestamptz,
	sign_ins int
);

CREATE TABLE IF NOT EXISTS sign_in_events (
	id bigserial PRIMARY KEY,
	google_sub text,
	email text,
	ok bool,
	reason text,
	ip text,
	at timestamptz DEFAULT now()
);

CREATE INDEX IF NOT EXISTS sign_in_events_at ON sign_in_events (at DESC);
