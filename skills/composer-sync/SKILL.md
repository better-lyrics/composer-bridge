---
name: composer-sync
description: Sync the lyrics open in Composer to the song through its `composer` MCP server - separate the vocals, place each line, auto-align the words, then refine syllable timing by listening to clips with timing clicks, looking at the Timeline's spectrogram and pitch, and reading vocal onsets (inspect_window gives all three for a window in one call). For a non-English song it also writes romanizations and translations. Use when the user asks to sync, time, align or re-time lyrics in Composer, fix syllable or word timing, or check that a song's timing is right.
---

# Composer sync

Composer runs in the user's browser. Composer Bridge relays MCP calls to the tab that has the project open. Every write is one undo step there, and lines you time are marked as timed by an agent until a person changes them, so a person still reviews your work. A synced non-English song also gets romanizations and translations (step 10), written the way the `composer-lyrics` skill describes.

## Use Composer's aligner, then your own ears and eyes

Use Composer's built-in `auto_align` for initial word timing. Refine and verify using your native listening and vision with `inspect_window` (or `listen`, `view_timeline` and `get_vocal_activity` on their own). Don't use external transcription, alignment or audio-analysis tools: no Whisper or other speech recognition, and no saving the clips to process them with scripts or libraries. If you can't hear the clips or see the images, tell the user instead of working around it.

## When the tools are missing or fail

Probe the endpoint (the port may differ, see `~/.composer-bridge/port.txt`):

```bash
curl -s -o /dev/null -w '%{http_code}\n' -X POST localhost:7777/mcp \
  -H 'Content-Type: application/json' -d '{"jsonrpc":"2.0","id":1,"method":"ping"}'
```

- Connection refused: Composer Bridge isn't running. Ask the user to start it.
- `200` but a tool says "Composer isn't connected": in Composer, Advanced settings, turn on "Let AI agents edit through Composer Bridge".
- `get_sync_state` or `inspect_window` is missing but the language tools are there: the Composer tab is older than the sync tools. Ask the user to reload Composer.
- `listen` returns no audio you can hear: your MCP client speaks a protocol older than 2025-03-26, or you don't take audio. Tell the user, and only go on with `view_timeline` and `get_vocal_activity` if they agree.

## Workflow

1. `list_projects`. With more than one project open, pass `projectId` on every call, `identify_agent` included.
2. `identify_agent` with your model name, its version if you know it, and the harness or app you run in. Timing tools refuse until you do; Composer records it in the project, its exports and its shared timing data.
3. `get_best_practices`, and follow it: it is Composer's house style for what is a line, background vocals, syllable splits and timing.
4. `get_sync_state`, and follow its `next` from here on.
5. **Vocals.** `separate_vocals`, then `wait_for_job` until `status` is `done`. On a CPU it takes several minutes. Call `wait_for_job` one call at a time, never several in parallel: parallel waits all return at once.
6. **Text.** Check the song language with `get_project`; if it is missing or wrong for what is sung, fix it with `set_project_language` (Auto-align reads it). Before timing, make the lines match what is sung: `delete_lines` for text that is never sung (notes, credits, section tags), `insert_lines` for sung lyrics missing from the text, `edit_lines` for wrong words and background vocals (`backgroundText`, an empty string clears it). In a duet or a song with a feature, give each lead line its singer with `set_singer` (`get_project` lists the singers; `newSinger` adds one by name). Read `get_lines` again after any of these: reconciling text can move a line's id to another row, and the reply lists `lineIdChanges`, `newLineIds` and `removedLineIds`.
7. **Lines.** For untimed lines, `listen` to the mix 30 s at a time (`source: "mix"`, `cues: "lines"`) and note where each line's first word starts. Place them with `set_line_timing`, begins only. A begin up to about 2 s off is fine: Auto-align looks around it. Give `end` only for a line followed by a long instrumental gap.
8. **Words.** `auto_align`, then `wait_for_job`. In the result, check `fellBack` lines (split evenly because the model couldn't place them; often a misspelling or a number written as digits, fix it with `edit_lines`, then align those lines again) and `guessedWords` first.
9. **Refine**, about 5 to 10 s at a time, through the whole song:
   - `inspect_window` for the window. One call gives the vocals with syllable clicks, the Timeline image, the vocal activity and each line's syllables with its `timingVersion`. A high click marks each syllable start, a low click each line start; a click before the sung syllable means it starts early, after means late. `activity.syllables[].beginOffsetMs` is how far each begin is from the nearest onset, and voiced runs show where notes are held. For fast passages pass `speed: 0.75` or `0.5`: the pitch stays, and `songTime` in the cue list stays in song seconds.
   - Fix with `set_word_timing`, passing the line's `timingVersion` from the reply. Take times from the numbers (onsets, voiced runs, the blocks list), not from pixels.
   - Inspect the window again to confirm.
   - `listen`, `view_timeline` and `get_vocal_activity` still work on their own: `listen` for longer stretches (up to 60 s) or the mix, `view_timeline` for up to 30 s to see where lines sit.
10. **Languages.** If any of the lyrics aren't English, write them once the timing and syllable splits are final, since a split changes the syllables a romanization is aligned to. Follow the `composer-lyrics` skill for the format and the warnings to clear; in short:
    - Lyrics in a non-Latin script (Japanese, Korean, Chinese, Cyrillic, and others): romanize with `set_transliterations`, the reading as sung, then fix any alignment warnings with `align_transliteration`.
    - Any non-English lyrics: translate into English with `set_translations` (`en`), one natural translation per line, background vocals in `backgroundText`. Add other languages only when the user asks.
    - In a mixed song, only the non-English lines need this. Finish with `get_project`: `linesWithIssues` should be 0.
11. **Hand off.** `flag_for_review` the lines you couldn't settle, with a one-sentence note each (a fade-out, an ad-lib under the lead). Finish with `get_sync_state`, and report what you changed, what you flagged, the romanizations and translations you wrote, and that every line you timed shows as agent-timed until the user checks it.

## Placing syllable edges

- A syllable starts where its first sound starts: the consonant for "s", "t" or "k", the vowel for "ah". Match the voice, not the beat. An onset within about 50 ms of the begin is usually the right edge; snap to it.
- To move a boundary two syllables share, use `boundaryTo` with `edge: "end"` on the earlier syllable (or `"begin"` on the later one): the neighbour's touching edge moves with it. Moving one side alone into its neighbour is refused.
- Keep real pauses. Flush syllables are right inside one breath, and wrong across a breath.
- A held note ends where its voiced run ends, not where the next line starts.
- A line Auto-align put in the wrong place: `set_line_timing` with `clearWordTiming: true` at the right begin, then `auto_align` with that `lineIds`. For a line in the right place with its words wrong, `auto_align` with `realign: true` redoes it inside its span.
- A short line Auto-align can't place (a tag, an ad-lib): `set_line_timing` with `syllables`, one `{begin, end}` per slot `get_lines` lists for the line.
- Linked lines with shared timing (a repeated chorus) move together: fix one copy and the others follow.
- Background vocals are `part: "background"`, in the orange lane of `view_timeline`.

## Splitting a word into syllables

Whole words by default. Split a word only where the singer holds one syllable far longer than the rest, and cut on the syllable boundary, not where the stretch starts (`hel|lo`, not `hell|o`). Write the split with `edit_lines` and the split character (usually `|`): `Test tag li|ne`. Composer spreads the word's time across the new pieces; place the cut with `set_word_timing` and `boundaryTo`, or `auto_align` the line with `realign: true`.

## Errors

- `needs-audio-file`: the project plays YouTube without a downloaded file. Ask the user to load the song through Composer Bridge or open the audio file.
- "Call identify_agent first": identify, then retry. Identify again after the user reloads Composer.
- "changed since you read it": the user is editing too. Read the lines again with `get_lines` before writing.
- `Unknown lineId`: a text edit moved it, or the user switched projects. Read `get_lines` again.
- An edit refused for overlap, length or the song's edges: the message names the syllables. Adjust both sides of the boundary.
- "didn't answer in time" or "disconnected before answering": the write may have landed. Read the lines before retrying. A job keeps running while the tab stays open, so call `wait_for_job` again; an unknown `jobId` means the tab reloaded, so check `get_sync_state` and start the step again.
- A job that ends `failed`: report its `error`. Don't start it again in a loop.
