//go:build !windows

package winidentity

func Run() (Result, error) { return Result{}, ErrPlatform }
