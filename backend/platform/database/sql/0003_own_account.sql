-- A change that people make to their own account, such as a new password or a
-- linked authenticator app, has no second person. The role matrix cannot
-- reach it either.
ALTER TABLE platform.change DROP CONSTRAINT change_no_approval_reason_check,
    ADD CONSTRAINT change_no_approval_reason_check
    CHECK (no_approval_reason IN ('installation', 'server_work', 'own_account', 'approvals_not_built'));
