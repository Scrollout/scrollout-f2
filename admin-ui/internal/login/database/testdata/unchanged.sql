-- A call that failed leaves the old session with its tokens, the old login attempt, and no new row.
DO $$ BEGIN
    ASSERT (SELECT count(*) = 1 FROM session WHERE tokens = convert_to('sealed 7', 'UTF8')), 'the old session changed';
    ASSERT (SELECT count(*) = 1 FROM session), 'a failed call left a session';
    ASSERT (SELECT count(*) = 1 FROM login_attempt), 'the login attempts changed';
END $$;
