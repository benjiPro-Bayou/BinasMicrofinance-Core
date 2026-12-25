-- What a client paid on loans in cash on one day.
CREATE INDEX payment_loan ON counter.payment (client_id, business_date) WHERE kind = 'loan';
