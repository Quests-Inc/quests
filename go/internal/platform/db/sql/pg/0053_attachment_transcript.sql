-- Voice-note transcripts live on the attachment card. The note shows the draft
-- under the audio player. Empty/NULL means "not recognized yet". Copying the
-- words into the note does not clear this column; a new file revision does.
ALTER TABLE attachment ADD COLUMN IF NOT EXISTS transcript TEXT;
GRANT UPDATE (transcript) ON attachment TO quests_app;
