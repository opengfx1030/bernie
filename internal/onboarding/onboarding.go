// Package onboarding derives the onboarding checklist of spec §3.1 and §11:
// the ordered steps that lead from a bare machine to a serving model. The
// steps come from the real state of the host (doctor report, setup plan,
// recipes, runs), so the CLI, the dashboard and the MCP server cannot
// disagree about what is missing.
//
// The package holds three things: the facts (the state of the host, gathered
// once), the steps (derived from the facts) and the jobs (the background
// runs of a step). Every front end reads the same document.
package onboarding

import "time"

// The state of a step.
//
//	done: the postcondition holds.
//	todo: something is missing and bernie can do it.
//	running: a job is doing it now.
//	blocked: only the operator can do it (it needs root).
//	skipped: the step does not apply to this host.
const (
	StateDone    = "done"
	StateTodo    = "todo"
	StateRunning = "running"
	StateBlocked = "blocked"
	StateSkipped = "skipped"
)

// The step ids, in the order of the path. They are stable: the dashboard,
// the scripts and the API use them.
const (
	StepHardware  = "hardware"
	StepAccess    = "access"
	StepROCm      = "rocm"
	StepPythonEnv = "python-env"
	StepContainer = "container"
	StepModel     = "model"
	StepRecipe    = "recipe"
	StepServe     = "serve"
	StepVerify    = "verify"
	StepBench     = "bench"
	StepTuning    = "tuning"
	StepPower     = "power"
)

// Document is the onboarding document: the ordered steps and the step the
// operator should do now.
type Document struct {
	Mode  string `json:"mode"`
	Next  string `json:"next"`
	Steps []Step `json:"steps"`
	// NextAction is the next step in words: the sentence that says what to
	// do and the command that does it. Every front end prints it.
	NextAction *NextAction `json:"next_action,omitempty"`
	// Facts are the numbers of this host with the reason why they matter.
	// The page shows them above the steps.
	Facts []Fact `json:"facts"`
	// FactsAgeS is the age in seconds of the facts behind the document. It
	// is 0 when the host was read now.
	FactsAgeS int `json:"facts_age_s"`
	// Recommendation is the recipe bernie recommends for this host: which
	// one, what it is and why. The CLI, the MCP server and the page read
	// this one record, so they cannot disagree about the choice.
	Recommendation *Recommendation `json:"recommendation,omitempty"`
	// Primary is the one action of the first run: the button the reader
	// presses. The CLI, the MCP server and the page read this one record,
	// so they cannot disagree about what the reader does next.
	Primary *Primary `json:"primary,omitempty"`
	// Path is the job of the whole path when one runs. The page re-attaches
	// to it after a reload and shows its progress and its Stop control.
	Path *PathJob `json:"path,omitempty"`
	// Stale is true when the document was served from the cache while it
	// was past its time to live: a refresh is running (spec §3.3).
	Stale bool `json:"stale"`
}

// Step is one step of the path.
type Step struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	State   string `json:"state"`
	Summary string `json:"summary"`
	Detail  string `json:"detail,omitempty"`
	// Command is the exact command that does the step.
	Command string `json:"command,omitempty"`
	// CanRun says that bernie can do the step itself, without root.
	CanRun bool `json:"can_run"`
	// RootCommands are the commands the operator runs as root. bernie never
	// runs them.
	RootCommands []string `json:"root_commands,omitempty"`
	// Progress is what a running step is doing now.
	Progress *Progress `json:"progress,omitempty"`
	// Problems are the doctor checks that hold the step back.
	Problems []Problem `json:"problems,omitempty"`
	// JobID is the id of the job of this step, when a job is running or
	// has just finished. The page re-attaches to it with the id.
	JobID string `json:"job_id,omitempty"`
	// JobState is the state of that job: running, done or failed.
	JobState string `json:"job_state,omitempty"`
	// Serving says that the server of the serve step answers requests now.
	// The page does not have to guess it from the phase.
	Serving bool `json:"serving,omitempty"`
	// WaitsFor is the id of the step that holds the path for this step. A
	// step that waits says so in words.
	WaitsFor string `json:"waits_for,omitempty"`
	// Action names what the step does, in the words of the reader. The
	// button of the step says this.
	Action string `json:"action,omitempty"`
	// Estimate says what the step costs: the time and the size it took the
	// last time it ran on this host. It is absent when the step never ran
	// here: the numbers are measured, never guessed.
	Estimate *Estimate `json:"estimate,omitempty"`
}

// PathJob is the job that runs the whole path: its id, its state and the
// step of the path it is on. The page re-attaches to it with the id.
type PathJob struct {
	ID       string       `json:"id"`
	State    string       `json:"state"`
	Step     string       `json:"step,omitempty"`
	Phase    string       `json:"phase,omitempty"`
	Progress *JobProgress `json:"progress,omitempty"`
}

// NextAction is the next step of the path in words: what to do, the
// sentence that says it and the command that does it. The CLI, the MCP
// server and the page print this one record, so they cannot disagree.
type NextAction struct {
	Step         string   `json:"step"`
	Title        string   `json:"title"`
	State        string   `json:"state"`
	Action       string   `json:"action"`
	Sentence     string   `json:"sentence"`
	Command      string   `json:"command,omitempty"`
	Root         bool     `json:"root"`
	RootCommands []string `json:"root_commands,omitempty"`
}

// Progress is the progress of a running step: the phase sentence and, when
// the step knows it, the fraction of the work that is done.
type Progress struct {
	Phase string `json:"phase,omitempty"`
	Done  int64  `json:"done,omitempty"`
	Total int64  `json:"total,omitempty"`
}

// Problem is one doctor check that holds a step back.
type Problem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix,omitempty"`
	Doc    string `json:"doc,omitempty"`
}

// Build derives the onboarding document from the facts. The steps come in
// the order of the path; the last three are extras that never block.
func Build(f *Facts) *Document {
	doc := &Document{Mode: f.Mode, Steps: []Step{}}
	if doc.Mode == "" {
		doc.Mode = "host"
	}
	doc.Steps = append(doc.Steps,
		hardwareStep(f),
		accessStep(f),
		rocmStep(f),
	)
	if f.Mode == "container" {
		doc.Steps = append(doc.Steps, containerStep(f))
	}
	doc.Steps = append(doc.Steps,
		pythonStep(f),
		modelStep(f),
		recipeStep(f),
		serveStep(f),
		verifyStep(f),
		benchStep(f),
		tuningStep(f),
		powerStep(f),
	)
	doc.Next = nextStep(doc.Steps)
	doc.Facts = factsOf(f)
	attachJobs(doc.Steps, f.Jobs)
	setWaitsFor(doc)
	doc.NextAction = nextAction(doc)
	doc.Recommendation = recommend(f)
	doc.Primary = primary(doc)
	doc.Path = pathJob(f)
	for i := range doc.Steps {
		doc.Steps[i].Estimate = estimateOf(f, doc.Steps[i].ID)
	}
	return doc
}

// nextAction is the next step of the path in words. It is nil when the path
// is complete.
func nextAction(doc *Document) *NextAction {
	if doc.Next == "" {
		return nil
	}
	for _, s := range doc.Steps {
		if s.ID != doc.Next {
			continue
		}
		return &NextAction{
			Step:         s.ID,
			Title:        s.Title,
			State:        s.State,
			Action:       s.Action,
			Sentence:     nextActionSentence(s),
			Command:      s.Command,
			Root:         len(s.RootCommands) > 0,
			RootCommands: s.RootCommands,
		}
	}
	return nil
}

// nextActionSentence says what to do next, and who does it. It is the same
// sentence in the CLI, in the MCP server and on the page.
func nextActionSentence(s Step) string {
	switch {
	case len(s.RootCommands) > 0:
		return "Copy the command, run it as root in a terminal, then press Re-check."
	case s.State == StateRunning:
		return s.Action + " is running now."
	case s.CanRun:
		return s.Action + ". bernie does it here."
	default:
		return s.Action + "."
	}
}

// setWaitsFor names the step that holds the path for every runnable step
// that comes after it. A step that waits says so in words, in every front
// end.
func setWaitsFor(doc *Document) {
	if doc.Next == "" {
		return
	}
	after := false
	for i := range doc.Steps {
		if doc.Steps[i].ID == doc.Next {
			after = true
			continue
		}
		if !after {
			continue
		}
		s := &doc.Steps[i]
		if s.State == StateTodo && s.CanRun {
			s.WaitsFor = doc.Next
		}
	}
}

// attachJobs gives every step the job that made it: the page re-attaches to
// the job of a step that runs, or that has just finished.
func attachJobs(steps []Step, jobs []Job) {
	for i := range steps {
		j := lastJob(jobs, steps[i].ID)
		if j == nil {
			continue
		}
		if j.State != JobRunning && !recentJob(j) {
			continue
		}
		steps[i].JobID = j.ID
		steps[i].JobState = j.State
	}
}

// recentJobAge is how long a finished job still belongs to its step: a page
// that reloads right after the run shows its result.
const recentJobAge = 5 * time.Minute

// recentJob reports whether a job finished a moment ago.
func recentJob(j *Job) bool {
	if j.FinishedAt == nil {
		return true
	}
	return time.Since(*j.FinishedAt) < recentJobAge
}

// nextStep returns the id of the step to do now: the first step of the path
// that is not done and not skipped. The extras never hold the path.
func nextStep(steps []Step) string {
	for _, s := range steps {
		if s.State == StateDone || s.State == StateSkipped {
			continue
		}
		if s.ID == StepBench || s.ID == StepTuning || s.ID == StepPower {
			continue
		}
		// A server that answers is not the next step: asking it a
		// question is.
		if s.ID == StepServe && s.Serving {
			continue
		}
		return s.ID
	}
	return ""
}
