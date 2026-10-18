package main

import "errors"

func (failedInput) Read([]byte) (int, error)   { return 0, errors.New("input failed") }
func (failedOutput) Write([]byte) (int, error) { return 0, errors.New("output failed") }
