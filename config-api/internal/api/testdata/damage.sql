-- A next hop that no save stores.
UPDATE revision SET content = '[{"domain": "a.example", "nextHop": {"host": "a b", "port": 25}, "spamLevel": 5}]'::jsonb;
UPDATE change_record SET new_values = '{"nextHop": {"host": "a b", "port": 25}, "spamLevel": 5}'::jsonb;
