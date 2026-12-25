-- Piece 2F: a client can take out a small amount of cash at the counter without
-- a second person. The back office says up to which amount.
ALTER TABLE platform.change DROP CONSTRAINT change_no_approval_reason_check,
    ADD CONSTRAINT change_no_approval_reason_check CHECK (no_approval_reason IN (
        'installation', 'server_work', 'own_account', 'approval_step', 'stop_first', 'small_amount'
    )) NOT VALID;
