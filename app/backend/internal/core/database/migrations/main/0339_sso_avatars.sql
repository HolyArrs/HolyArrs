-- A picture single sign-on brought follows the provider; one the person
-- uploaded does not. A person who took the provider's picture out is
-- remembered, or their next sign-in would put it back.
ALTER TABLE user_avatars ADD COLUMN from_sso INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN avatar_cleared INTEGER NOT NULL DEFAULT 0;
