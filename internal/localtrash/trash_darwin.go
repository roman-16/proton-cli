//go:build darwin

package localtrash

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var foundation = sync.OnceValue(func() error {
	_, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation",
		purego.RTLD_GLOBAL|purego.RTLD_NOW)
	return err
})

// featureUnsupported is NSFeatureUnsupportedError, what the Finder answers for a
// volume that keeps no trash.
const featureUnsupported = 3328

func Trash(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if err := foundation(); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))

	manager := objc.ID(objc.GetClass("NSFileManager")).Send(objc.RegisterName("defaultManager"))
	text := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), abs)
	url := objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("fileURLWithPath:"), text)
	var failure objc.ID
	if objc.Send[bool](manager, objc.RegisterName("trashItemAtURL:resultingItemURL:error:"), url, objc.ID(0), &failure) {
		return nil
	}
	if failure == 0 {
		return fmt.Errorf("the Trash refused %s", abs)
	}
	code := objc.Send[int](failure, objc.RegisterName("code"))
	if code == featureUnsupported {
		return ErrUnavailable
	}
	return fmt.Errorf("the Trash refused %s (error %d)", abs, code)
}
