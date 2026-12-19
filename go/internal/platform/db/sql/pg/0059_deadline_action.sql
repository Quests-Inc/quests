-- Replace binary expire_on_deadline semantics with 3-way deadline_action ('none', 'expire', 'fail').
-- Keep expire_on_deadline in sync for backwards compatibility.
ALTER TABLE quest ADD COLUMN deadline_action TEXT NOT NULL DEFAULT 'expire' CHECK (deadline_action IN ('none', 'expire', 'fail'));
UPDATE quest SET deadline_action = CASE WHEN expire_on_deadline = 1 THEN 'expire' ELSE 'none' END;

ALTER TABLE questtemplate ADD COLUMN deadline_action TEXT NOT NULL DEFAULT 'expire' CHECK (deadline_action IN ('none', 'expire', 'fail'));
UPDATE questtemplate SET deadline_action = CASE WHEN expire_on_deadline = 1 THEN 'expire' ELSE 'none' END;
