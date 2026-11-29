package onvif

import crand "crypto/rand"

// generateRandom 是 crypto/rand.Read 的薄封装，单独成函数便于在
// 测试里替换成确定性源（UUID 只需唯一性，不需可预测性防护）。
func generateRandom(buffer []byte) (int, error) {
	return crand.Read(buffer)
}
