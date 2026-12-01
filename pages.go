// <step while=>: a step that follows an API through its pages.

package main

import (
	"fmt"
	"time"
)

// defaultPageLimit caps a paged step that names no attempts=.
const defaultPageLimit = 1000

// pageInterval is the wait between the calls of a paged step. A poll waits by
// default.
func pageInterval(s Step) (time.Duration, error) {
	if s.Interval == "" {
		return 0, nil
	}
	return pollInterval(s)
}

// pages repeats the step's run while the predicate holds, and returns every
// body as one JSON list. Each call reads the body before it at .prev and its
// own position at .page.
//
// A step that still has pages left at the limit fails. A list that stops
// early reads as a whole list.
func (r *stepRunner) pages() (runBody, *callFailure, error) {
	interval, err := pageInterval(r.step)
	if err != nil {
		return runBody{}, nil, fmt.Errorf("%s: %w", r.where(), err)
	}
	limit := r.step.Attempts
	if limit <= 0 {
		limit = defaultPageLimit
	}

	data := r.data
	prevBody, hadPrev := data["prev"]
	prevPage, hadPage := data["page"]
	defer func() {
		restore(data, "prev", prevBody, hadPrev)
		restore(data, "page", prevPage, hadPage)
	}()

	var bodies []any
	var last any = map[string]any{}
	for page := 0; page < limit; page++ {
		data["prev"], data["page"] = last, page
		stepWatch.update(r.progress(page+1, limit, 0, last))
		out, fail, err := r.tryOnce(page+1, limit, last)
		if err != nil || fail != nil {
			return out, fail, err
		}
		if last, err = out.decode(); err != nil {
			return runBody{}, nil, fmt.Errorf("%s: page %d: %w", r.where(), page+1, err)
		}
		bodies = append(bodies, last)

		more, err := evalPredicate(r.step.While, pollContext(data, last))
		if err != nil {
			return runBody{}, nil, fmt.Errorf("%s: render while: %w", r.where(), err)
		}
		logVerbose("%s: page %d: while %q => %v", r.where(), page+1, r.step.While, more)
		if !more {
			text, err := marshalJSON(bodies)
			if err != nil {
				return runBody{}, nil, fmt.Errorf("%s: %w", r.where(), err)
			}
			return runBody{text: text, format: "json"}, nil, nil
		}
		if interval > 0 {
			pollSleep(interval)
		}
	}
	return runBody{}, nil, fmt.Errorf("%s: while %q still held after %d page(s). Raise attempts= if the list is that long, or check that the request reads .prev for the next page",
		r.where(), r.step.While, limit)
}
