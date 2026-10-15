package data

import (
	"github.com/jinzhu/copier"
	"google.golang.org/protobuf/types/known/timestamppb"
	"time"
)

// GoWind's converters handle nullable times; license models also have required time.Time values.
// 授权模型的非空时间需要值类型转换，避免深拷贝成 Unix 零值。
func requiredTimeConverter() []copier.TypeConverter {
	return []copier.TypeConverter{{SrcType: time.Time{}, DstType: &timestamppb.Timestamp{}, Fn: func(src any) (any, error) {
		t := src.(time.Time)
		if t.IsZero() {
			return (*timestamppb.Timestamp)(nil), nil
		}
		return timestamppb.New(t), nil
	}}}
}
