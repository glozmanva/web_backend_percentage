EXPLAIN (ANALYZE, BUFFERS)
SELECT count(*) FROM deposit_months
WHERE status = 'published' AND days_count = 29;

EXPLAIN (ANALYZE, BUFFERS)
SELECT deposit_months.*,
       (SELECT count(*) FROM deposit_month_likes l WHERE l.deposit_month_id = deposit_months.id) AS likes_count,
       CASE WHEN EXISTS (
           SELECT 1 FROM deposit_month_likes l WHERE l.deposit_month_id = deposit_months.id AND l.user_id = 0
       ) THEN 1 ELSE 0 END AS is_liked,
       CASE WHEN creator_id = 0 THEN 1 ELSE 0 END AS is_creator
FROM deposit_months
WHERE status = 'published' AND days_count = 29
ORDER BY month_number, id
LIMIT 10 OFFSET 10;
