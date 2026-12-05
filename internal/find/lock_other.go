//go:build !unix

package find

func Lock(string) (func(), error) {
	return func() {}, nil
}

func RLock(string) (func(), error) {
	return func() {}, nil
}
