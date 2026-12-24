-- Piece 1H: a change without a second person needs one of the few reasons
-- below. "approvals_not_built" is gone for new changes; old ones keep it, so
-- the list is not checked again for them. This is the only step that does not
-- work with the release before it: that release saved without a second person,
-- which is what this file ends. No live system exists yet.
ALTER TABLE platform.change DROP CONSTRAINT change_no_approval_reason_check,
    ADD CONSTRAINT change_no_approval_reason_check CHECK (no_approval_reason IN (
        'installation', 'server_work', 'own_account',
        -- Asking, answering and taking back a request, and work that is itself
        -- the look of a second person, such as emergency access.
        'approval_step',
        -- Something dangerous is stopped at once and checked afterwards.
        'stop_first'
    )) NOT VALID;
