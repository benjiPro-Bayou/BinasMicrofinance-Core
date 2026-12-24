-- What reports may read of groups and centers. Which ones a person may see is
-- decided where the clients are.

CREATE VIEW report.groups_members WITH (security_barrier) AS
SELECT m.group_id, g.number AS group_number, g.client AS group_name, g.kind, g.office_id, g.staff_id, m.member_id, m.from_on, m.until_on
FROM report.clients_groups g JOIN groups.member m ON m.group_id = g.client_id;

CREATE VIEW report.groups_meetings WITH (security_barrier) AS
SELECT t.group_id, g.number AS group_number, g.client AS group_name, g.office_id, g.staff_id, t.center_id, t.held_on, cardinality(t.present) AS present, cardinality(t.late) AS late,
    cardinality(t.absent) AS absent, cardinality(t.leave) AS on_leave
FROM report.clients_groups g JOIN groups.meeting t ON t.group_id = g.client_id;

GRANT SELECT ON report.groups_members, report.groups_meetings TO binas_report;
