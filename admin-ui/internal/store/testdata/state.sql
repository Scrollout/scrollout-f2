-- State before each attempt of rights.sql. The owner of the tables writes it, so no rule applies.
-- Rows 01 and 02 are active. Row 03 had no use for 61 minutes, and row 04 is 25 hours old.
INSERT INTO session (id_hash, account_issuer, account_subject, account_name, tokens, created_at, last_used_at) VALUES
(decode(repeat('01', 32), 'hex'), 'issuer', '1', 'one', '\x00', now(), now()),
(decode(repeat('02', 32), 'hex'), 'issuer', '2', 'two', '\x00', now(), now()),
(decode(repeat('03', 32), 'hex'), 'issuer', '3', 'three', '\x00', now() - interval '2 hours', now() - interval '61 minutes'),
(decode(repeat('04', 32), 'hex'), 'issuer', '4', 'four', '\x00', now() - interval '25 hours', now());
INSERT INTO login_attempt (state_hash, nonce, code_verifier, created_at) VALUES
(decode(repeat('01', 32), 'hex'), 'nonce', 'verifier', now()),
(decode(repeat('02', 32), 'hex'), 'nonce', 'verifier', now()),
(decode(repeat('03', 32), 'hex'), 'nonce', 'verifier', now() - interval '11 minutes');
