package ai

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	stackHeadFrames = 2 // where an exception was thrown, even inside a framework
	stackAppFrames  = 8 // own code kept for each exception
	stackLineBytes  = 800
)

var (
	stackFramePattern  = regexp.MustCompile(`^\s*at\s+\S`)
	stackOmitPattern   = regexp.MustCompile(`^\s*\.\.\. \d+ (?:more|common frames omitted)`)
	stackModulePattern = regexp.MustCompile(`^(?:[^/\s(]*/)+`)

	frameworkPackages = []string{
		"java.", "javax.", "jakarta.", "jdk.", "sun.", "com.sun.", "kotlin.", "kotlinx.", "scala.", "groovy.", "org.codehaus.groovy.",
		"org.springframework.", "org.apache.", "org.hibernate.", "org.mybatis.", "com.baomidou.", "com.alibaba.druid.", "com.zaxxer.",
		"com.mysql.", "org.postgresql.", "org.mariadb.", "io.netty.", "reactor.", "io.lettuce.", "redis.clients.", "org.redisson.",
		"feign.", "okhttp3.", "com.fasterxml.", "com.google.common.", "com.netflix.", "io.grpc.", "io.undertow.", "org.eclipse.jetty.",
		"io.micrometer.", "org.aspectj.", "org.slf4j.", "ch.qos.logback.", "net.sf.cglib.", "net.bytebuddy.", "rx.", "io.reactivex.",
	}
)

// compactStack folds the framework frames of a Java stack trace, so that every exception, every
// "Caused by" and the service's own code fit into the prompt. Other text is returned unchanged.
func compactStack(stack string) string {
	lines := strings.Split(strings.ReplaceAll(stack, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	frames, own, folded := 0, 0, 0
	flush := func() {
		if folded > 0 {
			out = append(out, fmt.Sprintf("\t...（省略 %d 行调用）", folded))
			folded = 0
		}
	}
	for _, line := range lines {
		if stackOmitPattern.MatchString(line) {
			continue
		}
		if !stackFramePattern.MatchString(line) {
			flush()
			frames, own = 0, 0
			if len(line) > stackLineBytes && len(lines) > 1 {
				line = limitBytes(line, stackLineBytes) + "……"
			}
			out = append(out, line)
			continue
		}
		frames++
		isOwn := !isFrameworkFrame(line)
		if isOwn {
			own++
		}
		if frames <= stackHeadFrames || (isOwn && own <= stackAppFrames) {
			flush()
			out = append(out, line)
			continue
		}
		folded++
	}
	flush()
	return strings.Join(out, "\n")
}

func isFrameworkFrame(line string) bool {
	frame := strings.TrimPrefix(strings.TrimSpace(line), "at ")
	frame = stackModulePattern.ReplaceAllString(strings.TrimSpace(frame), "")
	// generated proxies repeat the frame of the real class
	if strings.Contains(frame, "$$") {
		return true
	}
	for _, name := range frameworkPackages {
		if strings.HasPrefix(frame, name) {
			return true
		}
	}
	return false
}
