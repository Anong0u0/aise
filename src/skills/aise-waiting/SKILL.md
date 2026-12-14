---
name: aise-waiting
description: Fit the "waiting for you" marks in aise to how the user's own sessions end.
disable-model-invocation: true
---

aise marks a session `?` when its last reply waits for the user. The built-in rules cover only common wordings; add rules for the ones in this user's sessions. Miss as few as possible without marking sessions that don't wait.

1. Run `aise asks > <temp file>` and read the whole file, in parts if it is long. Each session has an ID, the sentence marked now, if any, and the end of its last reply, which is all that rules can see.
2. Before writing any rule, decide for each session whether it waits for the user. Judge by meaning:
   - It waits when the work can't go on until the user answers, chooses, approves, sends something or does a step themselves. This often comes without a question: "The upload needs your login", "I'll go on after you've checked the draft".
   - It doesn't wait when it only reports or explains, when its own work is still running, when the work is done and the user only has to try or restart something, or when it is just an opener ("What can I help you with?") or a courtesy ("Let me know if you have questions").
   - When the work is done and the reply offers to do more, the user decides. If there are such endings, show a real example of each form, the question ("Want me to also do X?") and the statement ("Tell me if you also want X"), and ask in one message which should be marked `?`.
3. Write a rules file, `{"waiting": [...], "add": [...], "ignore": [...]}`. `waiting` holds the IDs of every session you decided is waiting, including those already marked. `add` and `ignore` hold RE2 rules, each matched against one sentence at a time. A sentence that matches an `ignore` is never marked.
   - Group the missed endings by what the user has to do (choose, approve, send something, do a step), not by wording. A group needs endings from at least 3 days. Write one `add` rule per group, with its wordings joined by `|`.
   - Keep each wording to its short core, such as `\b[Tt]ell me (which|when|once)\b`, without names or topics. Future endings will be worded differently, so add other common ways to say the same thing in the languages these sessions use, except ones that could also appear in a plain report.
   - Use `ignore` for a kind of ending that is wrongly marked on at least 3 days.
4. Run `aise asks <rules file>`. It applies the rules on top of the user's current ones, and lists the days each rule gets right, the sessions wrongly marked and the ones missed. It also lists older sessions that change, which you haven't read, so check each one. Narrow or remove only the wording that marks a session wrongly, add missing wordings to their group, correct `waiting` where you misjudged, and run it again. Stop when each session still wrong would need a wording that fits only that session.
5. Show the user the result in their language, without regular expressions: how many sessions were missed and wrongly marked before and after, then for each rule what kind of ending gains or loses `?`, with two or three real endings, and any that will still be wrong. Ask which ones they agree to. If they reject part of a rule, change it, run step 4 again and show what changed.
6. Add the rules they agree to in `~/.config/aise/config.json` as `{"ask": {"add": [...], "ignore": [...]}}`, keeping everything already there.

If nothing is worth adding, say so and leave the config as it is.
