-- Voice-note transcripts live on the attachment card, not in the note text:
-- the note shows the draft under the audio player and search reads it from
-- here, so the same words are never indexed twice (in the card and in the body).
-- Empty/NULL means "not recognized yet"; "перенести в текст" clears it once the
-- words become the note's own text.
ALTER TABLE attachment ADD COLUMN IF NOT EXISTS transcript TEXT;
GRANT UPDATE (transcript) ON attachment TO quests_app;
