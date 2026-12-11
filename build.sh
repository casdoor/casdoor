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

version="${VERSION:-$(git describe --tags --abbrev=0 2>/dev/null || echo dev)}"
commit_id="${COMMIT_ID:-$(git rev-parse HEAD 2>/dev/null || echo unknown)}"
commit_offset="${COMMIT_OFFSET:-0}"

if [ "${commit_offset}" = "0" ] && git rev-parse "${version}" >/dev/null 2>&1; then
    commit_offset=$(git rev-list --count "${version}..HEAD")
fi

ldflags="-w -s -X github.com/casdoor/casdoor/util.Version=${version} -X github.com/casdoor/casdoor/util.CommitId=${commit_id} -X github.com/casdoor/casdoor/util.CommitOffsetString=${commit_offset}"

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="${ldflags}" -o server_linux_amd64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="${ldflags}" -o server_linux_arm64 .
