-- Another system never gets near the passwords and keys of this one.
CREATE OR REPLACE VIEW access.held AS
    SELECT a.user_id, coalesce(a.office_id, u.office_id) AS office_id, r.id AS role_id, r.offices, r.working_hours, r.known_network,
        r.exports, r.needs_app, x.action,
        CASE WHEN u.kind = 'person' THEN x.level WHEN x.level = 'both' THEN 'make' WHEN x.level = 'check' THEN 'see' ELSE x.level END AS level,
        x.largest, a.starts_on, a.ends_on
    FROM access.user_role a
    JOIN access.user_account u ON u.id = a.user_id
    JOIN access.role r ON r.id = a.role_id AND r.status = 'active'
    JOIN access.role_right x ON x.role_id = r.id
    WHERE u.kind = 'person' OR x.action NOT LIKE 'access.%' AND x.action NOT LIKE 'approvals.%' AND x.action NOT LIKE 'secrets.%'
    UNION ALL
    SELECT e.user_id, u.office_id, NULL, 'all', false, false, false, false, e.action, 'make', NULL, '-infinity', NULL
    FROM access.emergency e
    JOIN access.user_account u ON u.id = e.user_id AND u.kind = 'person'
    WHERE clock_timestamp() >= e.starts_at AND clock_timestamp() < e.ends_at;
