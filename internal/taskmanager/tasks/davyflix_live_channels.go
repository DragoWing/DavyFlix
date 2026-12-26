package tasks

import (
	"context"
	"fmt"
	"time"

	"github.com/Silo-Server/silo-server/internal/taskmanager"
)

const davyflixLiveChannelsInterval = time.Hour

type davyflixLiveBuilder interface {
	BuildAll(ctx context.Context) (int, error)
}

// DavyFlixLiveChannelsTask keeps the programmes of the DavyFlix Live channels
// laid out a week ahead, and gives titles that joined the library their turn.
type DavyFlixLiveChannelsTask struct{ builder davyflixLiveBuilder }

func NewDavyFlixLiveChannelsTask(builder davyflixLiveBuilder) *DavyFlixLiveChannelsTask {
	return &DavyFlixLiveChannelsTask{builder: builder}
}

func (t *DavyFlixLiveChannelsTask) Key() string  { return "davyflix_live_channels" }
func (t *DavyFlixLiveChannelsTask) Name() string { return "Build DavyFlix Live Channels" }
func (t *DavyFlixLiveChannelsTask) Description() string {
	return "Lays out what the 24/7 channels built from your library play, a week ahead."
}
func (t *DavyFlixLiveChannelsTask) Category() taskmanager.TaskCategory {
	return taskmanager.TaskCategoryLibrary
}
func (t *DavyFlixLiveChannelsTask) IsHidden() bool { return false }
func (t *DavyFlixLiveChannelsTask) DefaultTriggers() []taskmanager.TriggerConfig {
	return []taskmanager.TriggerConfig{
		{Type: taskmanager.TriggerTypeStartup},
		{Type: taskmanager.TriggerTypeInterval, IntervalMs: int64(davyflixLiveChannelsInterval / time.Millisecond)},
	}
}

func (t *DavyFlixLiveChannelsTask) Execute(ctx context.Context, progress taskmanager.ProgressReporter) error {
	progress.Report(0, "Building the channels")
	built, err := t.builder.BuildAll(ctx)
	if err != nil {
		return err
	}
	progress.Report(100, fmt.Sprintf("Built %d channels", built))
	return nil
}
