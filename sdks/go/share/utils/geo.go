// 本文件提供 WGS84、GCJ-02 与 BD-09 坐标转换，结果显式携带目标坐标系。
package utils

import (
	"github.com/unitedrhino/ur-kit/sdks/go/share/def"
	"github.com/suifengtec/gocoord"
)

// PositionToBaidu 将输入坐标规范为百度坐标，未知来源保留原值。
func PositionToBaidu(point def.Point) def.Point {
	gcp := gocoord.Position{Lon: point.Longitude, Lat: point.Latitude}
	switch point.CoordinateSystem {
	case def.CoordinateSystemMars:
		return ToDefPoint(def.CoordinateSystemBaidu, gocoord.GCJ02ToBD09(gcp))
	case def.CoordinateSystemEarth:
		return ToDefPoint(def.CoordinateSystemBaidu, gocoord.WGS84ToBD09(gcp))
	default: //默认百度坐标系
		return point
	}
}

// PositionToMars 将明确的 WGS84 或百度坐标转换为 GCJ-02，已规范或未知来源保留原值。
func PositionToMars(point def.Point) def.Point {
	gcp := gocoord.Position{Lon: point.Longitude, Lat: point.Latitude}
	switch point.CoordinateSystem {
	case def.CoordinateSystemBaidu:
		return ToDefPoint(def.CoordinateSystemMars, gocoord.BD09ToGCJ02(gcp))
	case def.CoordinateSystemEarth:
		return ToDefPoint(def.CoordinateSystemMars, gocoord.WGS84ToGCJ02(gcp))
	default:
		return point
	}
}

// PositionToEarth 将平台坐标转换为 WGS84，未标明来源时沿用平台默认坐标系。
func PositionToEarth(point def.Point) def.Point {
	if point.CoordinateSystem == "" {
		point.CoordinateSystem = def.SystemCoordinate
	}
	gcp := gocoord.Position{Lon: point.Longitude, Lat: point.Latitude}
	switch point.CoordinateSystem {
	case def.CoordinateSystemBaidu:
		return ToDefPoint(def.CoordinateSystemEarth, gocoord.BD09ToWGS84(gcp))
	case def.CoordinateSystemEarth:
		return point
	default: //默认高德坐标系
		return ToDefPoint(def.CoordinateSystemEarth, gocoord.GCJ02ToWGS84(gcp))
	}
}

// ToDefPoint 将转换库的经纬度封装为带坐标系的公共位置。
func ToDefPoint(coordinateSystem def.CoordinateSystem, position gocoord.Position) def.Point {
	return def.Point{Longitude: position.Lon, Latitude: position.Lat, CoordinateSystem: coordinateSystem}
}
