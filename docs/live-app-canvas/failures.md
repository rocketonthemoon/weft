# What can go wrong, and what weft does then

weft works on your real files, so every failure is planned for. Four rules hold everywhere:

1. A file is always whole: the old version or the new one, never half of one.
2. Before weft changes or deletes something, the earlier version is stored. If that fails, weft does not write.
3. After a failure weft deletes, sends and runs nothing by itself. It says what happened, and you choose. One exception, which you set up yourself:
   a scheduled task that was missed runs once.
4. A message says what happened, what is safe and what to do next.

"Test" names the check that proves a row. Tests that begin with `Test` are Go tests; the others are in `shell/test`. A row with "none" works by
design but has no test of its own.

## You

| What happens | What weft does | Test |
| --- | --- | --- |
| A wrong save, replace or design change | The last 50 versions of each file are in its History, also from before it was renamed, and come back with one click. Settings can keep more | an earlier version of a file comes back from its history |
| Changes discarded, or a file deleted in weft | "Deleted in weft" in Files brings it back, also after a restart | a file that was discarded comes back |
| Closing weft, a project or the window with unsaved text | Asks nothing; the text is there the next time, still not saved | closing asks nothing, and the text is there the next time, still not saved |
| Deleting a file or folder in Files | Asks first, until you say not to | deleting asks first, until the person does not want that |
| Files save themselves (a setting) and something else changed one | Does not write. Both texts stay, and you choose | files save themselves if the person wants that, but never over a change from elsewhere |
| Closing one file without saving | Asks, and keeps the text in the file's History as well | a file that is closed without saving can still be found in its history |
| Opening the home folder, a whole disk or a system folder | Says why that is risky, and opens it only after a yes | `TestWide` |
| The same file open in another editor | Nothing is overwritten: keep yours, or take the other one | no text is lost when a file changes elsewhere while you type |
| The project's folder renamed or deleted while it is open | Writes nothing, keeps what is not saved, goes on when it is back | the folder of the project goes away and comes back |
| Starting weft twice | The window that is open comes to the front | none |

## Agents

| What happens | What weft does | Test |
| --- | --- | --- |
| It crashes, hangs or never answers | Says so. Its changes stay in the review: keep, reject or undo | `TestAnAgentThatDiesOrHangs` |
| weft or the computer stops while it works | The thread is there again, with the files it changed. Waiting messages come back, and are not sent by themselves | `TestCutOffTurn`, `TestQueueIsKept` |
| You press Stop before it read your message | The message waits, and only you send it | `TestStopKeepsWhatWasNotRead` |
| It ends just when you send a message | It is answered once: in this turn or in the next | `TestMessageAtTheEnd` |
| It changes or deletes files | A turn, a file or one place in it can be undone. `.env` files too | `TestKeepRejectUndo`, `TestSecretFiles` |
| You change the same file | Undo leaves your version alone and names the file | `TestLateLook` |
| It asks for a file outside of the project | Refused | `TestFilesStayInside` |
| Two agents work at once | Each has its own changes, if they say which files they change (see below for commands) | `TestTwoThreadsAtOnce` |
| Files over 50 MB, or that can't be read | Can't be undone; the review names them | `TestLargeFilesAreLeftOut`, `TestTakeLeavesOutUnreadable` |
| A download of an agent is cut off | It never gets a place, and is cleared away at the next start | `TestHalfDownloadsGo` |

## weft itself

| What happens | What weft does | Test |
| --- | --- | --- |
| Stopped in the middle of writing one file | The old file, or the new one | `TestStopAnywhere`, `TestKilled` |
| Stopped in the middle of changing several files | Offers to finish it or to take it back | a change of several files that was cut off can be finished or taken back |
| One of many files can't be written | None stays changed, also when eight are written at a time | `TestManyOrNone` |
| The part that works with files (the core) crashes | A new one starts, and the window goes on. The second time in a minute it asks | the core is killed while an agent works: weft starts it again, and nothing is lost |
| The core does not answer for 30 seconds | Wait, or start it again | what does not answer is told once, and when it is back |
| The window crashes | It loads again, with unsaved text | the window breaks: text that was not saved is there again |
| The log | Help > Show the Log. Without typed text, contents of files or secrets | the log leaves out secrets, and has a limit |

## Your app

| What happens | What weft does | Test |
| --- | --- | --- |
| It crashes, or does not start | Says so on the canvas: start again, or let the agent fix it | a crash says so, on the canvas and outside of weft, and starts again |
| Its page hangs or breaks | weft goes on, and offers to load the pages again | a page of the app that never ends does not stop weft, and is loaded again |
| Its port is taken | Names the port and what can be done, also when the program goes on without it | `TestPortTaken`, `TestAPortThatIsTaken`, a program that goes on without its port says which port is taken |
| It runs in containers, with another port outside than inside | Asks Docker for the port on this computer, and takes the container that serves pages, not the API or the database | `TestContainers` |
| Its containers go on after Stop, or after weft was closed | Stops them with Ctrl+C, then by force, within 11 seconds | `TestContainers` |
| Its container opens no port, or Docker does not run | Says so, and what to do | `TestContainers`; the second by hand |
| weft was killed and its server still runs | Ends it at the next start, and no other program | `TestLeftovers` |

## Git

| What happens | What weft does | Test |
| --- | --- | --- |
| Changing the branch or getting changes with uncommitted work | Keeps a version first, "Before switching to ..." in History. Also of ignored files that git would overwrite | `TestGitTakesNothingUnseen` |
| Changes in the way of a branch | Asks; can set them aside and bring them back | changes in the way are never lost when the branch changes |
| Someone else pushed first, or conflicts | Never forces; conflicts are solved in weft | someone else was faster: nothing is overwritten, and conflicts are solved here |
| A lock left by a git that was cut off | Explains it, and removes it when you say so, if it is older than a minute | `TestGitTakesNothingUnseen` |
| Files with several kinds of line endings | Says that saving makes them all the same | a file with different line endings: weft says what saving does |

## The computer

| What happens | What weft does | Test |
| --- | --- | --- |
| Shutdown, restart, log-off | Keeps text and threads first, asks nothing, and is done in a few seconds | a shutdown is never held up, not even by text that can't be kept |
| Power cut | Files are whole. Unsaved text is kept about every half second while you pause, and every 2 seconds while you type | `TestStopAnywhere`; a true power cut is not tested |
| Sleep | Counts as no failure; weft connects and looks at the files again | sleep does not count |
| The disk is full | The old file stays whole. Warns under 1 GB; under 200 MB agents don't start | `TestFullDisk`, `TestNoRoom` |
| No rights, read-only, or a file in use | Says which, and changes nothing | `TestProtected` |
| A drive goes, and an empty folder is left in its place | Writes nothing into it | `TestFolderIsGone` |

## weft's own data

| What happens | What weft does | Test |
| --- | --- | --- |
| `weft.db` is damaged or gone | Takes the newest good daily copy, keeps the damaged file, and says what is missing | weft's own data is damaged: the last copy takes its place, and the project is whole |
| It is from a newer weft, not writable, or the disk is full | Says so and offers Try again. Changes nothing | what keeps weft from opening its data is said in words |
| A stored version is damaged | Is never written into your file | `TestDamagedVersion` |
| Kept text is damaged | Is put aside, and weft starts | a damaged one is put aside |
| `settings.json` has a mistake | Says in which line, goes on with what it had, and changes nothing in the file | settings.json is edited in the tab, and a mistake in it takes nothing away |
| Another program changes `settings.json` at the same time | Takes that over, and overwrites nothing | `TestSettingsFile`, another program's change is taken over, and not overwritten |
| Another program, such as a virus scanner, reads a file while weft replaces it (Windows) | Waits up to a second for it, then says that another program uses the file | `TestWriteWhileAnotherProgramReads` |

## Agents that control weft

| What happens | What weft does | Test |
| --- | --- | --- |
| An agent goes round in circles | After every 100 uses of weft in one turn the thread says so, and weft notifies you if it is not in front. Stop ends all of it | `TestManyUses` |
| A page loads again, or goes away, while an agent uses it | The agent hears it, and can go on with the new page | a page that loads again in the middle is said, and the agent can go on |
| You click or type in a page that an agent uses | You have the page, and the agent waits until you let it go on | a click of the person takes the page over, until they let the agent go on |
| You answer late | The agent hears that you have not answered yet, and goes on waiting. Nothing is done without your answer | `TestSlowAnswer` |
| Something changed between the question and your answer, such as one more commit to push | Nothing is done, and the agent looks again | `TestGitTools` |
| weft's core breaks or starts again | The keys from before open nothing. A new one comes with the next request | `TestKeysEndWithTheCore` |
| An agent that another one started asks for more | It starts with the same access, can't start others, and stops with the first | `TestAgentTools` |
| The web search is offline, used up or refuses a key | The agent hears which it is, in words, and works on without it | `TestWebTool` |
| A site wants to know that a person is there | weft does not answer it. The agent waits, and you answer, stop it, or use the search service | `web.test.mjs` |
| A page on the web never finishes loading, or can't be read | What is there is read after a few seconds. One page that fails does not hide the others | `web.test.mjs`, `TestWebTool` |
| An address on the web is a PDF or another file | It is not shown as an empty page. The search service reads it if you use that; otherwise the agent hears that it is a file | `web.test.mjs`, `TestWebTool` |
| You type while an agent opens a page | The keyboard stays with you | `web.test.mjs` |
| A page on the web leads to this computer, opens windows, or wants the camera or your place | All of that is refused | `web.test.mjs` |

## Work that goes on by itself

| What happens | What weft does | Test |
| --- | --- | --- |
| An agent proposes a check that does something else than it says | The person reads the whole command and what is behind it first. Hidden signs and more than one line are left out, and what changed meanwhile is asked about again | `TestChecksThatAnAgentProposes` |
| You press Stop while an earlier check still runs | It ends at once | `TestAnEarlierCheckHoldsUpNothing` |
| An agent says "done", and the project is broken | The checks find it and the agent repairs it | `TestAnAgentRepairsWhatItBroke` |
| It can't repair it, or changes nothing | After three times, or the same error twice, it is your turn | `TestRepairsEnd`, `TestARepairThatFails` |
| Something was broken before | It is shown, and not sent to the agent | `TestWhatWasBrokenBefore` |
| An agent changes what a check runs, also in a script behind the script | weft shows the new one and asks again before it runs | `TestAScriptThatChangesAsksAgain`, `TestNothingRunsThatIsNotShown` |
| It does so while other checks run | Each one is compared right before it starts | `TestAScriptThatChangesBetweenTwoChecks` |
| A Makefile does something that weft does not understand | You see all of it, not a part that looks harmless | `TestNothingRunsThatIsNotShown` |
| A check never ends | It is stopped after 5 minutes, or when you press Stop | `TestACheckThatHangs`, `TestACheckThatDoesNotEnd` |
| An agent says that a goal is reached, and it is not | It is not believed while a check fails | `TestReachedIsOnlyBelievedWhenTheChecksPass` |
| An agent only talks and gets nowhere | The goal stands still after three such turns and says so | `TestAGoalThatStandsStill` |
| An agent uses tools each turn, but nothing changes any more | The goal pauses after five such turns and says so. The turns are counted beside it | `TestAGoalThatTurnsInCircles` |
| Two agents wait for each other | The second one hears it at once, and does its own part | `TestWaitingForEachOther` |
| You pause a goal while its checks run | What failed is shown, and nothing goes to the agent | `TestAPauseWhileTheChecksRunIsAPause` |
| A goal waits for you, and you ask something else | The agent hears what it waited for, and can say at once that it still does | `TestTheAgentHearsWhatAGoalWaitedFor` |
| Your plan with the provider is used up in the middle of a goal | The goal is paused, also when the agent still worked in that turn | `TestAGoalAtTheLimit`, `TestAGoalStopsAtTheLimitOfThePlan` |
| weft is closed during a goal | It is paused, and only you let it go on | `TestNothingStartsAfterARestart`, after weft was closed a goal waits for the person |
| A scheduled task was due while weft was closed | It runs once when weft is back, and says so. One for a single day that is more than a week ago does not run | `TestWhenItIsDue`, what was missed runs once when weft is back, and says so |
| The computer's clock was ahead for a while | Tasks go on by the right time | `TestAClockThatWasAheadSilencesNothing` |
| A task is due while its last run still goes on | That time is skipped, and the list says why | `TestSchedule` |
| A task is due while another task still goes on | It shows what it waits for, and runs after that | `TestScheduleSaysWhatItWaitsFor` |
| An agent wants to schedule something | You are asked each time. The run may do no more than that agent, and hears that an agent wrote it | `TestAnAgentSchedules`, `TestScheduleOfAnAgent` |
| You press Stop, and a server that the agent started by itself goes on | The thread names it. It ends when you close the project. Not on Windows, and on a Mac not a program of Apple's that hides itself: weft can't see those | `TestStopSaysWhatGoesOn` |
| You press Stop while the agent still starts | What you wrote waits for you | `TestStopWhileItStarts` |
| A command changes a file that another, finished thread had changed | It belongs to the thread that ran the command, so it is in its review, its checks and its undo | `TestFinishedThreadOwnsNoLaterChange` |
| An agent sends one message of more than 10 MB, or an answer without an end | The first ends the agent, with the true reason. The second is cut at 2 MB, and says so | `TestMessageThatIsTooLarge`, `TestLongAnswerIsCut` |
| Many finished threads of tasks and helpers | Their agents end after 10 minutes without work, and start again with a message | `TestAgentsRest` |
| You press Stop while subagents work | They stop too, and nothing that the agent would say about it comes afterwards | `TestStopOneSubagentOrAll` |
| You write while a subagent works | Your message does not wait for it | `TestAMessageDoesNotWaitForSubagents` |
| weft is closed while something runs in the background | It is shown as stopped, and nothing seems to run | `internal/agent/behind_test.go` |
| An agent names a link, a folder or a huge file as the output of a command | Only a plain file is read, and only its end | `TestOnlyAPlainFileIsRead` |
| The key of an agent is missing or wrong | Its own words, with a button to its settings. The new key counts from the next message on | `TestChangedSettingsCountAtOnce` |

## Someone means harm

| What | What weft does | Test |
| --- | --- | --- |
| A project that was cloned or unpacked names a program in its git settings | weft starts no git there until the person presses Run or "Trust this project" in Source Control | `TestGitWaitsForTrust` |
| A project holds its own `powershell.exe` or `git.exe` (Windows) | Terminals and git start by their whole path | `TestShellIsNotTheProjects`, `TestGitIsNotTheProjects` |
| `package.json` is a link to a device, or names two scripts alike | Only normal files inside the project are read, by their exact names | `TestDetectStaysInside` |
| A file of code is made to keep weft busy for ever | Reading it ends after a fixed amount of work, and that file is left out | `TestScanEnds` |
| An agent writes into git's settings, also through a link or in a folder below | Refused | `TestAgentCantReachGitsSettings`, `TestGitIsLeftAlone` |
| An agent changes the script behind an approved command, and starts it | The app stops, and the person approves it again | `TestAgentCantChangeWhatRuns` |
| An agent hides something in a question, or changes it while the person reads | Invisible characters show, empty space is shortened, and a question stays as it is | `TestQuestionsHideNothing`, `TestQuestionsStayAsTheyAre` |
| An agent goes on after Stop | Its files and commands are refused | `TestQuestionsStayAsTheyAre` |
| A page left something at the address that weft gets later | It is cleared before weft's own page loads | `attack.test.mjs` |
| A page takes the keyboard while the person types into weft | The browser refuses it. In the seconds after a click in the page, when it does not, weft stops the key and puts the letter where the person was | `attack.test.mjs` |
| A page fills the whole screen and looks like something else | weft says so on top of it, and Esc always leaves. Other windows have to ask | `attack.test.mjs` |
| The person chose "Ask always", but the agent decides by itself about its own files and commands | weft puts it into its mode that asks, and keeps it there. If it can't, it says so and does not claim it | `TestAskAlwaysHoldsTheAgentToo`, `TestAskAlwaysNeedsTheAgent` |
| An agent changes a file or runs a command through weft without asking | In "Ask always" weft asks. With "Ask for risky" it asks before commands, and before files that other programs run by themselves | `TestAskAlwaysMeansFilesAndCommands`, `TestCommandsAsk` |
| An agent asks for one thing and does another | A yes is for exactly that text, command, folder and environment, and for one time | `TestOneYesIsForWhatWasShown` |
| An agent gives a command a harmless title | The command itself, its folder and what else belongs to it show first. The title stands below as what the agent says | `TestCardsSayWhatRuns` |
| Something calls itself a tool of weft | That name is not enough: its input has to fit too | `TestNameOfWeftsToolIsNotEnough` |
| An agent changes a git hook and commits | weft names the hook and asks before it runs | `TestCommitAsksAboutNewHooks` |
| An agent proposes how to run the app | The script behind each command shows before anything starts | `TestRunShowsTheScript` |
| An agent changes a script that you always allow | You are asked again | `TestAlwaysIsForThisScript` |
| A page sets so many cookies that nothing on this computer answers | weft gets no cookies | `attack.test.mjs` |
| A page opens a window that looks like a dialog of weft | It always has a normal frame, and is never always on top | `attack.test.mjs` |

## What weft can't promise

- **What is inside a file that a check starts.** weft shows and compares commands, scripts and recipes. `python3 check.py` stays the same command when
  an agent changes `check.py`, as the tests themselves change too.
- **The last moments of typing** before a power cut: up to 2 seconds.
- **A broken or lost disk.** The history is on the same computer. Push, or make a backup elsewhere.
- **What a command does outside of the project.** Agents and commands run with your rights.
- **What a git hook starts.** weft asks when the hook itself is new or changed. A hook that runs the project's own scripts runs them as they are now.
- **Commits and branches of an agent.** Undo puts files back, and not git's history. If that moved meanwhile, weft says so.
- **Another git repository inside the project.** weft notices changes there and names the folder, but can't undo them.
- **Whose change it was, when two agents run commands at once.** A command does not say which files it changes, so both threads show the file, and
  Reject in one of them takes it back for both.
- **Files that git ignores, when a command deletes them.** Only `.env` files are copied before an agent's turn, and not those inside a folder that is
  ignored as a whole.
- **Secret files.** Copies of `.env` files are in weft's own folder. Only your user can read them there, but so can every program that you run.

- **What a page tells an agent.** A page can hold text that tries to mislead it. weft marks such text as content, but an agent
  can still fall for it. Use full access only for apps and agents that you trust.
- **What a click does in your app.** Clicks are real: they can send a mail or change data there. weft can't take that back.
- **What an agent searches for.** It goes to the search service or the search engine that you chose. weft tells agents to put no secrets or code into it, but can't
  check that. Turn "The web" off in Settings if that is not all right for a project.
- **Files and commands that an agent does by itself.** "Ask always" covers them if the agent has a mode that asks, as Claude and Codex
  do: weft puts it into that mode. What you allowed for good in the agent's own settings is still not asked. With "Ask for risky" the agent
  goes by its own choice, which stands beside it. Add only agents that you trust.
- **What an approved command loads.** An agent can change files that the running app reads, such as its configuration, and these run with it.
- **A thread's key.** Programs that run as you could read it while the agent runs. It gives them no more than what that
  thread may do in weft.

## Try it yourself in five minutes

These can't be tested by a program. Use a project that is pushed or copied.

1. Type something into a file, don't save, and restart the computer with weft open. Nothing may hold up the restart. Open weft: the text is
   there, "Not saved".
2. Do the same, but end weft in the Task Manager or Activity Monitor.
3. Let an agent work on something longer, and shut the lid for a minute. Open it: the thread goes on, or says where it stopped.
4. Rename the project's folder while it is open. weft says that it is gone. Rename it back: weft goes on.
5. Open a project on a USB stick, pull it out, and put it in again.
