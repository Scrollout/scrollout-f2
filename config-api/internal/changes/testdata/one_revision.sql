-- A save that failed leaves nothing: the only revision is the one of the first change.
DO $$ BEGIN ASSERT (SELECT count(*) = 1 FROM revision), 'a failed save left a revision'; END $$;
