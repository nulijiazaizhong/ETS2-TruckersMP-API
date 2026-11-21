package services

import (
	"errors"
	"fmt"
	"net/http"
)

type Error struct {
	Status  int
	Code    int
	Message string
	Cause   error
}

func (e *Error) Error() string {
	if e.Cause == nil {
		return e.Message
	}
	return fmt.Sprintf("%s: %v", e.Message, e.Cause)
}
func (e *Error) Unwrap() error { return e.Cause }

func NewError(status, code int, message string, cause error) *Error {
	return &Error{Status: status, Code: code, Message: message, Cause: cause}
}

func AsError(err error) *Error {
	var serviceErr *Error
	if errors.As(err, &serviceErr) {
		return serviceErr
	}
	return &Error{Status: http.StatusInternalServerError, Code: 500, Message: "服务暂时不可用", Cause: err}
}
