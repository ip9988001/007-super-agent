# cap-ops-jdk25

## 一句话
Temurin JDK 25 toolchain for compiling, running, packaging, inspecting Java, and serving files.

## 何时用
用 JDK 25 编译运行 Java、打包或反编译字节码

## 怎么调
```bash
export JAVA_HOME=/data/tools/jdk25
export PATH="/data/tools/jdk25/bin:$PATH"        # 不前置就只能写全路径

/data/tools/jdk25/bin/javac -d /tmp/out Foo.java
/data/tools/jdk25/bin/jar --list --file app.jar
/data/tools/jdk25/bin/jar --extract --file app.jar --destination /tmp/unpack
/data/tools/jdk25/bin/javap -p -c /tmp/out/Foo.class      # 反编译成字节码（含私有成员）
/data/tools/jdk25/bin/jshell -q                            # 交互/管道跑片段
/data/tools/jdk25/bin/jwebserver -b 127.0.0.1 -p 8899 -d /tmp/site &   # 临时静态服务
```
与逆向栈的关系：**Ghidra（`02/G-ghidra.md`）与 REA（`02/R-rea.md`）靠它跑**（Ghidra 要 ≥21）；手上有 jar/class 时先用 `jar --list` + `javap -p -c` 把结构摊开，再决定要不要上 Ghidra/REA。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
