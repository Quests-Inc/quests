-- Unified recurrence (RFC 5545 RRULE + FREQ=CYCLE) via eventtemplate -> event
-- and questtemplate.recurrence / recurrence_start.

CREATE TABLE IF NOT EXISTS eventtemplate (
    id SERIAL PRIMARY KEY,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    all_day INTEGER NOT NULL DEFAULT 1,
    start_time TEXT NOT NULL DEFAULT '00:00',
    duration_seconds INTEGER NOT NULL DEFAULT 0,
    color TEXT NOT NULL DEFAULT '#5a8a9a',
    icon TEXT NOT NULL DEFAULT 'calendar',
    custom_icon TEXT,
    cover_attachment_id INTEGER REFERENCES attachment(id) ON DELETE SET NULL,
    cover_focus INTEGER NOT NULL DEFAULT 50,
    recurrence TEXT NOT NULL DEFAULT '',
    recurrence_start TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

ALTER TABLE event ADD COLUMN template_id INTEGER REFERENCES eventtemplate(id) ON DELETE SET NULL;
ALTER TABLE event ADD COLUMN occurrence_date TEXT;
ALTER TABLE event ADD COLUMN cancelled INTEGER NOT NULL DEFAULT 0;

CREATE UNIQUE INDEX IF NOT EXISTS ix_event_template_occ
    ON event (template_id, occurrence_date)
    WHERE template_id IS NOT NULL AND occurrence_date IS NOT NULL;

ALTER TABLE questtemplate ADD COLUMN recurrence TEXT NOT NULL DEFAULT '';
ALTER TABLE questtemplate ADD COLUMN recurrence_start TEXT NOT NULL DEFAULT '';

-- Backfill questtemplate.recurrence from legacy schedule columns.
UPDATE questtemplate
SET recurrence = 'FREQ=DAILY'
WHERE recurrence = '' AND (freq IS NULL OR lower(trim(freq)) IN ('', 'daily'));

UPDATE questtemplate
SET recurrence = COALESCE(
    (
        SELECT 'FREQ=WEEKLY;BYDAY=' || string_agg(
            CASE trim(d)
                WHEN '0' THEN 'MO'
                WHEN '1' THEN 'TU'
                WHEN '2' THEN 'WE'
                WHEN '3' THEN 'TH'
                WHEN '4' THEN 'FR'
                WHEN '5' THEN 'SA'
                WHEN '6' THEN 'SU'
            END,
            ','
        )
        FROM unnest(string_to_array(weekdays, ',')) AS d
        WHERE trim(d) IN ('0','1','2','3','4','5','6')
    ),
    'FREQ=DAILY'
)
WHERE recurrence = '' AND lower(trim(freq)) = 'weekly';

UPDATE questtemplate
SET recurrence = COALESCE(
    (
        SELECT 'FREQ=MONTHLY;BYMONTHDAY=' || string_agg(trim(d), ',')
        FROM unnest(string_to_array(monthdays, ',')) AS d
        WHERE trim(d) ~ '^[0-9]+$' AND trim(d)::int BETWEEN 1 AND 31
    ),
    'FREQ=MONTHLY;BYMONTHDAY=1'
)
WHERE recurrence = '' AND lower(trim(freq)) = 'monthly';

UPDATE questtemplate
SET
    recurrence = 'FREQ=CYCLE;INTERVAL=' || GREATEST(1, LEAST(366, COALESCE(cycle_length, 4))) ||
        ';BYCYCLEDAY=' || COALESCE(
            NULLIF((
                SELECT string_agg(trim(d), ',')
                FROM unnest(string_to_array(cycle_days, ',')) AS d
                WHERE trim(d) ~ '^[0-9]+$'
            ), ''),
            '1'
        ),
    recurrence_start = COALESCE(cycle_start, '')
WHERE recurrence = '' AND lower(trim(freq)) = 'cycle';
