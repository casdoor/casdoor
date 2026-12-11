#!/bin/bash
#try to connect to google to determine whether user need to use proxy
curl www.google.com -o /dev/null --connect-timeout 5 2> /dev/null
if [ $? == 0 ]
then
    echo "Successfully connected to Google, no need to use Go proxy"
else
    echo "Google is blocked, Go proxy is enabled: GOPROXY=https://goproxy.cn,direct"
    export GOPROXY="https://goproxy.cn,direct"
fi

# Stamp the version with -ldflags instead of editing util/variable.go, which would leave
# the build dirty; vulnerability scanners read util.Version from the binary's build info
version=${VERSION:-$(git describe --tags --match 'v[0-9]*' --abbrev=0 2>/dev/null || echo dev)}
commit_id=$(git rev-parse HEAD 2>/dev/null || echo unknown)
commit_offset=$(git rev-list --count "${version}..HEAD" 2>/dev/null || echo 0)
ldflags="-w -s -X github.com/casdoor/casdoor/util.Version=${version} -X github.com/casdoor/casdoor/util.CommitId=${commit_id} -X github.com/casdoor/casdoor/util.CommitOffset=${commit_offset}"

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="${ldflags}" -o server_linux_amd64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="${ldflags}" -o server_linux_arm64 .
