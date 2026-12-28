package httpapi

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
)

var requestValidator = newRequestValidator()

func newRequestValidator() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(fld reflect.StructField) string {
		name := strings.SplitN(fld.Tag.Get("json"), ",", 2)[0]
		if name == "-" || name == "" {
			return fld.Name
		}
		return name
	})
	return v
}

// decodeAndValidateJSONBody decodes a bounded JSON body and validates struct tags.
func decodeAndValidateJSONBody(r *http.Request, target any) error {
	if err := decodeJSONBody(r, target); err != nil {
		return err
	}
	return validateStruct(target)
}

// validateStruct validates a query or command DTO using validator/v10 struct tags.
func validateStruct(target any) error {
	err := requestValidator.Struct(target)
	if err == nil {
		return nil
	}
	var ve validator.ValidationErrors
	if ok := isValidationErrors(err, &ve); ok && len(ve) > 0 {
		parts := make([]string, 0, len(ve))
		for _, fe := range ve {
			if fe.Param() != "" {
				parts = append(parts, fmt.Sprintf("%s failed %s=%s", fe.Field(), fe.Tag(), fe.Param()))
			} else {
				parts = append(parts, fmt.Sprintf("%s failed %s", fe.Field(), fe.Tag()))
			}
		}
		return fmt.Errorf("validation failed: %s", strings.Join(parts, "; "))
	}
	return err
}

func isValidationErrors(err error, target *validator.ValidationErrors) bool {
	if ve, ok := err.(validator.ValidationErrors); ok {
		*target = ve
		return true
	}
	return false
}
