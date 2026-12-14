\set ON_ERROR_STOP on
BEGIN;
DO $$
BEGIN
    IF current_database() <> 'deposit_month_indexes_db' THEN
        RAISE EXCEPTION 'Use deposit_month_indexes_db for this demonstration';
    END IF;
END
$$;
CREATE INDEX IF NOT EXISTS idx_deposit_months_published_days_month_id
    ON deposit_months (days_count, month_number, id)
    WHERE status = 'published';
ANALYZE deposit_months;
COMMIT;
