---
description: Pin this session (or an agent) to cpin
argument-hint: [name] [short note]
---
Add this session to the user's cpin list.

1. From the conversation, choose (use anything the user gave in $ARGUMENTS instead):
   - **name**: short, kebab-case, easy to recall (e.g. `q3-report`, `api-log-review`)
   - **description**: one sentence on what this session is about, in the language
     the user has been writing in
   - **tags**: 2–4 comma-separated keywords
2. Run: `cpin add session "<name>" --desc "<description>" --tags "<tags>"`
   (the session ID and folder are detected automatically).
3. If the user wants to pin an agent definition rather than this session:
   `cpin add agent "<name>" "<agent-name>" --desc "..." --cwd "<folder>"`
4. Confirm in one line what was pinned and how to open it (`cpin <name>`). Mention
   that `/rename <name>` gives the session the same display name, if they want.
