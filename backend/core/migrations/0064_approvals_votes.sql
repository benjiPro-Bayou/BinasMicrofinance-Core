-- Piece 2G: the credit committee votes. A no or no opinion is kept like a yes,
-- with its reason, and everybody votes once.

ALTER TABLE approvals.step DROP CONSTRAINT step_what_check;
ALTER TABLE approvals.step ADD CONSTRAINT step_what_check
    CHECK (what IN ('sent', 'approved', 'rejected', 'sent_back', 'corrected', 'taken_back', 'reminded', 'raised', 'ended', 'against', 'abstained'));
ALTER TABLE approvals.step ADD CONSTRAINT step_vote_check CHECK (what NOT IN ('against', 'abstained') OR reason <> '' AND user_id IS NOT NULL);

DROP INDEX approvals.step_one_yes;
CREATE UNIQUE INDEX step_one_vote ON approvals.step (request_id, user_id) WHERE what IN ('approved', 'against', 'abstained');

DROP TRIGGER not_the_maker ON approvals.step;
CREATE TRIGGER not_the_maker BEFORE INSERT ON approvals.step
    FOR EACH ROW WHEN (NEW.what IN ('approved', 'rejected', 'sent_back', 'against', 'abstained')) EXECUTE FUNCTION approvals.not_the_maker();
