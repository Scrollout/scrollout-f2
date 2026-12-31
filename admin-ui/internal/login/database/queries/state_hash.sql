-- The row rules show only the row with this hash. The value ends with the transaction.
SELECT set_config('f2.key', encode(@hash::bytea, 'hex'), true);
