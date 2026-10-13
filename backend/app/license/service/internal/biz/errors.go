package biz

import "github.com/go-kratos/kratos/v2/errors"

func InvalidSecretReference() error {
	return errors.BadRequest("INVALID_SECRET_REFERENCE", "secret purpose and owner are required")
}
