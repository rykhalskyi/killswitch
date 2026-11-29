package engine

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/rykhalskyi/killswitch/internal/actions"
	"github.com/rykhalskyi/killswitch/internal/config"
)

// Status queries every configured switch and returns a comprehensive report.
func (e *Engine) Status(ctx context.Context) (*StatusReport, error) {
	report := &StatusReport{Context: e.kubeCtx}

	if e.state.ActiveOp != nil {
		report.Incomplete = true
		report.IncompleteMsg = fmt.Sprintf("Operation %s (%s) was interrupted and did not complete", e.state.ActiveOp.Op, e.state.ActiveOp.Action)
		opStr := fmt.Sprintf("%s (%s)", e.state.ActiveOp.Op, e.state.ActiveOp.Action)
		report.ActiveOp = &opStr
	}
	if e.state.LastCompletedOp != nil {
		last := e.state.LastCompletedOp
		lastStr := fmt.Sprintf("%s %s (status: %s, ok: %d, failed: %d)", last.Action, last.Op, last.Status, last.OK, last.Failed)
		report.LastCompletedOp = &lastStr
	}

	for i := range e.cfg.Switches {
		sw := &e.cfg.Switches[i]
		st, err := e.switchStatus(ctx, sw)
		if err != nil {
			// Keep one bad switch from hiding every other switch's status.
			st = SwitchStatus{
				ID:          sw.ID,
				Name:        sw.Name,
				Description: sw.Description,
				Workflow:    sw.Workflow,
				State:       SwitchUnknown,
				Error:       err.Error(),
			}
		}
		report.Switches = append(report.Switches, st)
	}

	fluxID := e.FluxSwitchID()
	if fluxID != "" {
		resources, global, err := e.fluxResources(ctx, fluxID)
		if err != nil {
			return nil, err
		}
		report.Resources = resources
		report.GlobalStatus = global
	} else {
		report.GlobalStatus = GlobalStatusUnknown
	}

	return report, nil
}

// StatusForSwitch returns the live status of one switch.
func (e *Engine) StatusForSwitch(ctx context.Context, switchID string) (*SwitchStatus, error) {
	sw := e.cfg.SwitchByID(switchID)
	if sw == nil {
		return nil, fmt.Errorf("unknown switch %q", switchID)
	}
	st, err := e.switchStatus(ctx, sw)
	if err != nil {
		return nil, err
	}
	return &st, nil
}

func (e *Engine) switchStatus(ctx context.Context, sw *config.Switch) (SwitchStatus, error) {
	wf := e.cfg.Workflows[sw.Workflow]
	st := SwitchStatus{
		ID:          sw.ID,
		Name:        sw.Name,
		Description: sw.Description,
		Workflow:    sw.Workflow,
	}
	if wf == nil {
		st.State = SwitchUnknown
		return st, nil
	}
	st.Requires = wf.Requires.Flux
	st.OneWay = wf.OneWay

	stateNow, err := e.switchState(ctx, sw.ID)
	if err != nil {
		// Record the probe failure on the switch and keep observing its steps;
		// the caller can still render the other switches.
		st.State = SwitchUnknown
		st.Error = err.Error()
	} else if wf.OneWay {
		// One-way switches are actions, not two-position toggles, so they
		// report readiness instead of DEFAULT/MODIFIED.
		st.State = oneWayState(stateNow)
	} else {
		st.State = stateNow
	}

	for _, step := range wf.Steps {
		handler, err := e.registry.Get(step.Action)
		if err != nil {
			st.Steps = append(st.Steps, StepStatus{Step: step.ID, Action: step.Action, Target: step.Target, State: string(SwitchUnknown), Error: err.Error()})
			continue
		}
		observed, exists, err := handler.Observe(ctx, step)
		if err != nil {
			st.Steps = append(st.Steps, StepStatus{Step: step.ID, Action: step.Action, Target: step.Target, State: string(SwitchUnknown), Error: err.Error()})
			continue
		}
		ss := StepStatus{
			Step:     step.ID,
			Action:   step.Action,
			Target:   step.Target,
			Exists:   exists,
			Observed: observed,
			Original: e.originalFor(sw.ID, wf.ID, step),
		}
		ss.State = e.stepState(step, handler, observed, exists, ss.Original)
		st.Steps = append(st.Steps, ss)
	}
	return st, nil
}

func (e *Engine) stepState(step config.Step, handler actions.Handler, observed any, exists bool, original any) string {
	if !exists {
		return string(SwitchMissing)
	}
	defaultDesired, defaultErr := handler.Desired(step, string(DirectionDefault), original)
	modifiedDesired, modifiedErr := handler.Desired(step, string(DirectionModified), original)
	defaultMatch := defaultErr == nil && handler.Equal(observed, defaultDesired)
	modifiedMatch := modifiedErr == nil && handler.Equal(observed, modifiedDesired)
	if defaultErr != nil {
		defaultMatch = !modifiedMatch
	}
	switch {
	case defaultMatch && modifiedMatch:
		return string(SwitchDefault)
	case modifiedMatch:
		return string(SwitchModified)
	case defaultMatch:
		return string(SwitchDefault)
	default:
		return string(SwitchMixed)
	}
}

// switchState derives the DEFAULT/MODIFIED/MIXED/DRIFT position from live
// observation.
func (e *Engine) switchState(ctx context.Context, switchID string) (SwitchState, error) {
	sw := e.cfg.SwitchByID(switchID)
	if sw == nil {
		return SwitchUnknown, fmt.Errorf("unknown switch %q", switchID)
	}
	wf := e.cfg.Workflows[sw.Workflow]
	if wf == nil || len(wf.Steps) == 0 {
		return SwitchUnknown, nil
	}

	defaultMatches, modifiedMatches, expectedMatches, expectedKnown := 0, 0, 0, 0
	for _, step := range wf.Steps {
		handler, err := e.registry.Get(step.Action)
		if err != nil {
			return SwitchUnknown, err
		}
		observed, exists, err := handler.Observe(ctx, step)
		if err != nil {
			return SwitchUnknown, err
		}
		if !exists {
			return SwitchMissing, nil
		}
		original := e.originalFor(sw.ID, wf.ID, step)
		defaultDesired, defaultErr := handler.Desired(step, string(DirectionDefault), original)
		modifiedDesired, modifiedErr := handler.Desired(step, string(DirectionModified), original)
		defaultMatch := defaultErr == nil && handler.Equal(observed, defaultDesired)
		modifiedMatch := modifiedErr == nil && handler.Equal(observed, modifiedDesired)
		if defaultErr != nil {
			defaultMatch = !modifiedMatch
		}
		if defaultMatch {
			defaultMatches++
		}
		if modifiedMatch {
			modifiedMatches++
		}
		if expected, ok := e.expectedFor(sw.ID, wf.ID, step, handler); ok {
			expectedKnown++
			if handler.Equal(observed, expected) {
				expectedMatches++
			}
		}
	}

	// One-way buttons have no default baseline to drift from: they are simply
	// ready (targets up) or already applied (targets down). Reporting DRIFT
	// after a node is manually powered back on would misrepresent the button.
	if !wf.OneWay && expectedKnown > 0 && expectedMatches == 0 {
		if defaultMatches == len(wf.Steps) || modifiedMatches == len(wf.Steps) {
			return SwitchDrift, nil
		}
	}
	if defaultMatches == len(wf.Steps) {
		return SwitchDefault, nil
	}
	if modifiedMatches == len(wf.Steps) {
		return SwitchModified, nil
	}
	return SwitchMixed, nil
}

// oneWayState maps a one-way workflow's internal position onto the action
// vocabulary. One-way switches are buttons, so they never report
// DEFAULT/MODIFIED to operators or JSON consumers.
func oneWayState(state SwitchState) SwitchState {
	switch state {
	case SwitchDefault:
		return SwitchReady
	case SwitchModified:
		return SwitchDown
	case SwitchMixed, SwitchDrift:
		return SwitchPartial
	default:
		return state
	}
}

// legacyGlobalStatus preserves the Phase 1/2 Flux global status semantics.
func (e *Engine) legacyGlobalStatus(ctx context.Context) GlobalStatus {
	fluxID := e.FluxSwitchID()
	if fluxID == "" {
		return GlobalStatusUnknown
	}
	_, global, err := e.fluxResources(ctx, fluxID)
	if err != nil {
		return GlobalStatusPartial
	}
	return global
}

func (e *Engine) fluxResources(ctx context.Context, switchID string) ([]ResourceStatusItem, GlobalStatus, error) {
	sw := e.cfg.SwitchByID(switchID)
	if sw == nil {
		return nil, GlobalStatusUnknown, nil
	}
	wf := e.cfg.Workflows[sw.Workflow]
	if wf == nil {
		return nil, GlobalStatusUnknown, nil
	}

	allSuspended := true
	allMatchesOriginal := true
	anyMissing := false
	var resources []ResourceStatusItem

	for _, step := range wf.Steps {
		item := ResourceStatusItem{
			Kind:      step.Target.Kind,
			Namespace: step.Target.Namespace,
			Name:      step.Target.Name,
		}
		if orig, ok := e.state.OriginalSuspended[step.Target.Key()]; ok {
			v := orig
			item.OriginalSuspended = &v
		}
		if e.state.ActiveOp != nil {
			if rs, ok := e.state.ActiveOp.ResourceStates[step.Target.Key()]; ok {
				item.ActivePhase = string(rs.Phase)
			}
		}

		if e.fluxClient == nil {
			item.Exists = false
			anyMissing = true
			resources = append(resources, item)
			continue
		}
		info, err := e.fluxClient.GetResource(ctx, step.Target.Kind, step.Target.Namespace, step.Target.Name)
		if err != nil {
			if apierrors.IsNotFound(err) {
				item.Exists = false
				item.Ready = "NotFound"
				anyMissing = true
				allSuspended = false
				allMatchesOriginal = false
			} else {
				return nil, GlobalStatusPartial, fmt.Errorf("getting resource %s: %w", step.Target.Key(), err)
			}
		} else {
			item.Exists = true
			item.CurrentSuspended = info.Suspended
			item.Generation = info.Generation
			item.ObservedGeneration = info.ObservedGeneration
			item.Ready = info.Ready
			item.ReadyReason = info.ReadyReason
			item.ReadyMessage = info.ReadyMessage
			item.LaggingObservation = info.ObservedGeneration < info.Generation
			if !info.Suspended {
				allSuspended = false
			}
			orig := false
			if item.OriginalSuspended != nil {
				orig = *item.OriginalSuspended
			}
			if info.Suspended != orig {
				allMatchesOriginal = false
			}
		}
		resources = append(resources, item)
	}

	last := e.state.LastCompletedOp
	switch {
	case anyMissing:
		return resources, GlobalStatusPartial, nil
	case allSuspended:
		return resources, GlobalStatusModified, nil
	case allMatchesOriginal && last != nil && last.Action == string(ActionRestore):
		return resources, GlobalStatusDefault, nil
	default:
		return resources, GlobalStatusPartial, nil
	}
}
