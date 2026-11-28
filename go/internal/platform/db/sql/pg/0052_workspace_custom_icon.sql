-- Custom image for a workspace, same idea as questline/note/event icons.
ALTER TABLE workspace ADD COLUMN IF NOT EXISTS custom_icon TEXT;
GRANT UPDATE (custom_icon) ON workspace TO quests_app;
