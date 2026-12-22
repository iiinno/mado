#!/bin/sh
# アプリの署名の鍵を data/ に作る。data/ は git に入らない
set -eu
umask 077
mkdir -p data
if [ -e data/android.jks ]; then
  echo "鍵はすでにあります: data/android.jks"
  exit 0
fi
PASSWORD=$(openssl rand -hex 24)
printf 'password=%s\n' "$PASSWORD" > data/android.properties
export PASSWORD
"$JAVA_HOME/bin/keytool" -genkeypair -keystore data/android.jks -storetype PKCS12 -alias mado \
  -keyalg RSA -keysize 3072 -validity 20000 -dname CN=mado -storepass:env PASSWORD
