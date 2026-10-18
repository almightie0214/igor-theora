package main

import ()

type accountLogSink func([]byte)

func (sink accountLogSink) Write(data []byte) (int, error) {
	sink(data)
	return len(data), nil
}
