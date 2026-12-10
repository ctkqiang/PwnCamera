package tests

import (
	"bufio"
	"context"
	"fmt"
	. "github.com/ctkqiang/pwncamera/internal/network/rtsp"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseSDPVideoAndAudio(t *testing.T) {
	sdp := strings.Join([]string{
		"v=0",
		"o=- 123456 1 IN IP4 192.168.1.10",
		"s=Camera Main Stream",
		"t=0 0",
		"m=video 0 RTP/AVP 96",
		"a=rtpmap:96 H264/90000",
		"a=x-dimensions:1920,1080",
		"a=framerate:25",
		"a=control:trackID=1",
		"a=sendonly",
		"m=audio 0 RTP/AVP 97",
		"a=rtpmap:97 MPEG4-GENERIC/16000/1",
		"a=control:trackID=2",
		"a=recvonly",
	}, "\r\n")

	info := ParseSDP(sdp, "rtsp://192.168.1.10:554/stream1/")
	if info.SessionName != "Camera Main Stream" {
		t.Errorf("会话名解析错误: %q", info.SessionName)
	}
	if !info.HasVideo || !info.HasAudio {
		t.Fatalf("应同时检测到视频轨与音频轨: %+v", info)
	}
	if info.AudioWarning == "" {
		t.Error("存在活跃音频轨时应生成隐私警告")
	}
	if len(info.Tracks) != 2 {
		t.Fatalf("应有 2 条轨道，实际 %d", len(info.Tracks))
	}

	video := info.Tracks[0]
	if video.Codec != "H264" || video.ClockRate != 90000 || video.Resolution != "1920x1080" || video.Framerate != "25" || video.Control != "trackID=1" {
		t.Errorf("视频轨解析异常: %+v", video)
	}

	audio := info.Tracks[1]
	if audio.Codec != "MPEG4-GENERIC" || audio.ClockRate != 16000 || audio.Channels != "1" || audio.Control != "trackID=2" {
		t.Errorf("音频轨解析异常: %+v", audio)
	}
}

func TestParseSDPStaticPayloadAndSanitization(t *testing.T) {
	sdp := "v=0\r\n" +
		"s=Cam\x1b[31m\tInjected\r\n" +
		"m=video 0 RTP/AVP 26\r\n" +
		"a=framesize:26 1280-720\r\n" +
		"m=audio 0 RTP/AVP 0\r\n" +
		"a=inactive\r\n"

	info := ParseSDP(sdp, "")
	if strings.ContainsAny(info.SessionName, "\x1b\t\r\n") {
		t.Errorf("会话名未清洗控制字符: %q", info.SessionName)
	}
	if !info.HasVideo || info.Tracks[0].Codec != "MJPEG" || info.Tracks[0].Resolution != "1280x720" {
		t.Errorf("静态 MJPEG 轨道解析异常: %+v", info.Tracks[0])
	}
	// inactive 音频轨不应触发活跃录音告警。
	if info.HasAudio {
		t.Errorf("inactive 音频轨不应判定为活跃音频: %+v", info)
	}
}

func TestInspectLiveMockRTSPServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("启动模拟 RTSP 服务失败: %v", err)
	}
	defer func() { _ = listener.Close() }()

	sdpBody := "v=0\r\ns=MockIPC\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H265/90000\r\nm=audio 0 RTP/AVP 0\r\n"

	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}

			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				reader := bufio.NewReader(c)
				hasAuth := false
				for {
					line, readErr := reader.ReadString('\n')
					if readErr != nil {
						return
					}
					if strings.HasPrefix(strings.ToLower(line), "authorization:") {
						hasAuth = true
					}
					if line == "\r\n" || line == "\n" {
						break
					}
				}

				if !hasAuth {
					_, _ = c.Write([]byte("RTSP/1.0 401 Unauthorized\r\nCSeq: 1\r\nWWW-Authenticate: Basic realm=\"cam\"\r\n\r\n"))
					return
				}

				reply := fmt.Sprintf("RTSP/1.0 200 OK\r\nCSeq: 1\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s", len(sdpBody), sdpBody)
				_, _ = c.Write([]byte(reply))
			}(conn)
		}
	}()

	host, portStr, _ := net.SplitHostPort(listener.Addr().String())
	port, _ := strconv.Atoi(portStr)
	url := BuildURL(host, port, "/live", "admin", "secret")

	probe, info := Inspect(context.Background(), url, 2*time.Second)
	if !probe.StreamAvailable {
		t.Fatalf("Inspect 应成功认证并读取 SDP: %+v", probe)
	}
	if !info.HasVideo || !info.HasAudio || info.Tracks[0].Codec != "H265" || !strings.Contains(info.Tracks[1].Codec, "PCMU") {
		t.Fatalf("SDP 解析结果异常: %+v", info)
	}
}

// TestSanitizeSDPFieldStripsUnicodeFormatChars 去掉零宽字符、双向覆盖与控制字符，
// 避免设备用不可见字符伪装字段内容或藏指令。
func TestSanitizeSDPFieldStripsUnicodeFormatChars(t *testing.T) {
	raw := "cam\u202Eevil\u200Bname\x1b[31m"

	got := SanitizeSDPField(raw, 200)

	for _, bad := range []rune{'\u202E', '\u200B', '\x1b'} {
		if strings.ContainsRune(got, bad) {
			t.Errorf("输出仍含不可见字符 %U: %q", bad, got)
		}
	}

	if !strings.Contains(got, "cam") || !strings.Contains(got, "evil") {
		t.Errorf("可见文本不应丢失: %q", got)
	}
}
