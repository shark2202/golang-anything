# Linux 验收环境：Go + Python + Node + JDK + Ruby + C 工具链
FROM golang:1.24-bookworm

RUN apt-get update && apt-get install -y --no-install-recommends \
    python3 python3-pip curl ca-certificates gnupg ruby-full default-jdk libjna-java gcc g++ make bubblewrap \
    && curl -fsSL https://deb.nodesource.com/setup_22.x | bash - \
    && apt-get install -y --no-install-recommends nodejs \
    && rm -rf /var/lib/apt/lists/*

ENV PATH="/usr/local/go/bin:${PATH}"
ENV JAVA_HOME=/usr/lib/jvm/default-java
ENV GOLANG_ANYTHING_JNA=/usr/share/java/jna.jar
WORKDIR /src
COPY . .

# 只做构建预热；验收在容器启动时运行，便于挂载最新源码。
RUN go build ./... && go vet ./... && go build -o golang-anything .

CMD ["python3", "scripts/verify_acceptance.py"]
