-- State before each attempt of rights.sql. The owner of the tables writes it, so no rule applies.
-- 100 applied, 200 failed, 300 refused but still waiting, 400 published and waiting, 500 only stored.
INSERT INTO revision (number, base_number, content) VALUES
(100, NULL, '[]'), (200, 100, '[]'), (300, 100, '[]'), (400, 100, '[]'), (500, 400, '[]');
INSERT INTO change_record (revision_number, actor_issuer, actor_subject, actor_name, domain, action, new_values)
SELECT number, 'issuer', 'subject', 'name', 'a.example', 'add', '{}' FROM revision;
INSERT INTO publication (revision_number) VALUES (100), (200), (300), (400);
INSERT INTO refusal (revision_number, reason) VALUES (200, 'invalidContent'), (300, 'invalidContent');
INSERT INTO apply_result (revision_number, result) VALUES (100, 'applied'), (200, 'failed');
UPDATE current_publication SET number = 400;
