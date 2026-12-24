-- Text files followed for their changes: the file as last fetched, which the
-- next version is compared with. NULL for every other feed.
ALTER TABLE feeds ADD COLUMN text_body TEXT;
