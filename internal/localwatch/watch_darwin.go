//go:build darwin

package localwatch

import (
	"fmt"
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
)

type fsevents struct {
	createString  func(alloc uintptr, text string, encoding uint32) uintptr
	createArray   func(alloc uintptr, values *uintptr, count int, callbacks uintptr) uintptr
	release       func(ref uintptr)
	createStream  func(alloc uintptr, callback uintptr, context *streamContext, paths uintptr, since uint64, latency float64, flags uint32) uintptr
	setQueue      func(stream uintptr, queue uintptr)
	start         func(stream uintptr) bool
	stop          func(stream uintptr)
	invalidate    func(stream uintptr)
	releaseStream func(stream uintptr)
	createQueue   func(label string, attr uintptr) uintptr
	arrayTypes    uintptr
	callback      uintptr
}

type streamContext struct {
	version, info, retain, release, describe uintptr
}

const (
	utf8Encoding  = 0x08000100
	sinceNow      = ^uint64(0)
	flagNoDefer   = 0x2
	flagWatchRoot = 0x4
)

var (
	api = sync.OnceValues(load)

	watchersMu sync.Mutex
	watchers   = map[uintptr]func(){}
	nextID     uintptr
)

func load() (*fsevents, error) {
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return nil, err
	}
	cs, err := purego.Dlopen("/System/Library/Frameworks/CoreServices.framework/CoreServices", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return nil, err
	}
	system, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return nil, err
	}
	f := &fsevents{}
	purego.RegisterLibFunc(&f.createString, cf, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&f.createArray, cf, "CFArrayCreate")
	purego.RegisterLibFunc(&f.release, cf, "CFRelease")
	purego.RegisterLibFunc(&f.createStream, cs, "FSEventStreamCreate")
	purego.RegisterLibFunc(&f.setQueue, cs, "FSEventStreamSetDispatchQueue")
	purego.RegisterLibFunc(&f.start, cs, "FSEventStreamStart")
	purego.RegisterLibFunc(&f.stop, cs, "FSEventStreamStop")
	purego.RegisterLibFunc(&f.invalidate, cs, "FSEventStreamInvalidate")
	purego.RegisterLibFunc(&f.releaseStream, cs, "FSEventStreamRelease")
	purego.RegisterLibFunc(&f.createQueue, system, "dispatch_queue_create")
	if f.arrayTypes, err = purego.Dlsym(cf, "kCFTypeArrayCallBacks"); err != nil {
		return nil, err
	}
	f.callback = purego.NewCallback(func(_, info, _, _, _, _ uintptr) uintptr {
		watchersMu.Lock()
		changed := watchers[info]
		watchersMu.Unlock()
		if changed != nil {
			changed()
		}
		return 0
	})
	return f, nil
}

// Start watches root, and calls changed whenever something under it changes.
// FSEvents watches a whole tree at once, so skip has nothing to leave out.
func Start(root string, _ func(rel string) bool, changed func()) (*Watcher, error) {
	f, err := api()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	watchersMu.Lock()
	nextID++
	id := nextID
	watchers[id] = changed
	watchersMu.Unlock()
	forget := func() {
		watchersMu.Lock()
		delete(watchers, id)
		watchersMu.Unlock()
	}

	path := f.createString(0, root, utf8Encoding)
	if path == 0 {
		forget()
		return nil, fmt.Errorf("watch %s: the path could not be handed to FSEvents", root)
	}
	defer f.release(path)
	paths := f.createArray(0, &path, 1, f.arrayTypes)
	if paths == 0 {
		forget()
		return nil, fmt.Errorf("watch %s: the path could not be handed to FSEvents", root)
	}
	defer f.release(paths)
	sc := &streamContext{info: id}
	stream := f.createStream(0, f.callback, sc, paths, sinceNow, 1.0, flagNoDefer|flagWatchRoot)
	runtime.KeepAlive(sc)
	if stream == 0 {
		forget()
		return nil, fmt.Errorf("watch %s: FSEvents refused the folder", root)
	}
	f.setQueue(stream, f.createQueue("proton-cli.localwatch", 0))
	if !f.start(stream) {
		f.invalidate(stream)
		f.releaseStream(stream)
		forget()
		return nil, fmt.Errorf("watch %s: FSEvents would not start", root)
	}
	return &Watcher{failed: make(chan error, 1), stop: func() {
		f.stop(stream)
		f.invalidate(stream)
		f.releaseStream(stream)
		forget()
	}}, nil
}
