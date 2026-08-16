package scheduler_test

import (
	"errors"
	"testing"
	"time"

	"github.com/forest/patrol-scheduler/internal/domain"
	"github.com/forest/patrol-scheduler/internal/scheduler"
)

// TestUploadBeforeReturnIsRejected checks that a track log or a photo can only be uploaded once
// the team is back at the station. The two hour upload window is counted from the return, and
// the assessment counts a plan as completed once it carries records, so a record accepted while
// the plan is still a draft or still out in the field is a record with no window to be late
// against and a patrol that reads as finished before it has been rung.
func TestUploadBeforeReturnIsRejected(t *testing.T) {
	c := &clock{t: time.Date(2026, 6, 15, 7, 0, 0, 0, testZone)}
	svc, st, _ := newService(c, nil)

	upload := func(id, key string) error {
		_, err := svc.UploadRecord(scheduler.UploadRecordInput{
			PatrolID:       id,
			IdempotencyKey: key,
			Record:         domain.PatrolRecord{Kind: "track", Content: "gps-track"},
		})
		return err
	}

	createPatrol(t, svc, "NR-1", 16, []string{"R-01", "R-02"}, []string{"RT-N"}, false)

	// draft
	if err := upload("NR-1", "k-draft"); !errors.Is(err, scheduler.ErrNotReportable) {
		t.Fatalf("draft: err=%v want ErrNotReportable", err)
	}
	if _, err := svc.ReservePatrol("NR-1", false); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	// reserved
	if err := upload("NR-1", "k-reserved"); !errors.Is(err, scheduler.ErrNotReportable) {
		t.Fatalf("reserved: err=%v want ErrNotReportable", err)
	}
	if _, err := svc.DispatchPatrol("NR-1"); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	// dispatched
	if err := upload("NR-1", "k-dispatched"); !errors.Is(err, scheduler.ErrNotReportable) {
		t.Fatalf("dispatched: err=%v want ErrNotReportable", err)
	}
	c.t = time.Date(2026, 6, 16, 6, 0, 0, 0, testZone)
	if _, err := svc.DepartPatrol("NR-1"); err != nil {
		t.Fatalf("depart: %v", err)
	}
	// active, still out in the field
	if err := upload("NR-1", "k-active"); !errors.Is(err, scheduler.ErrNotReportable) {
		t.Fatalf("active: err=%v want ErrNotReportable", err)
	}

	// Nothing was attached and the plan did not move.
	got, ok := st.GetPatrol("NR-1")
	if !ok {
		t.Fatal("patrol missing")
	}
	if len(got.Records) != 0 {
		t.Fatalf("records=%d want 0 before the team is back", len(got.Records))
	}
	if got.State != domain.StateActive {
		t.Fatalf("state=%s want active", got.State)
	}

	// Once the team is back the same upload is accepted.
	c.t = time.Date(2026, 6, 16, 17, 0, 0, 0, testZone)
	if _, err := svc.ReturnPatrol("NR-1"); err != nil {
		t.Fatalf("return: %v", err)
	}
	c.t = time.Date(2026, 6, 16, 18, 0, 0, 0, testZone)
	if err := upload("NR-1", "k-returned"); err != nil {
		t.Fatalf("returned: %v", err)
	}
	got, _ = st.GetPatrol("NR-1")
	if got.State != domain.StateReported {
		t.Fatalf("state=%s want reported", got.State)
	}
	if len(got.Records) != 1 {
		t.Fatalf("records=%d want 1", len(got.Records))
	}

	// A cancelled plan takes no records either.
	createPatrol(t, svc, "NR-2", 17, []string{"R-03", "R-04"}, []string{"RT-N"}, false)
	if _, err := svc.CancelPatrol("NR-2"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if err := upload("NR-2", "k-cancelled"); !errors.Is(err, scheduler.ErrNotReportable) {
		t.Fatalf("cancelled: err=%v want ErrNotReportable", err)
	}
}
