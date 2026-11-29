#!/bin/sh
set -eu
export DEVELOPER_DIR=/Volumes/HomeboxXcode/Xcode.app/Contents/Developer
sudo -n env "DEVELOPER_DIR=$DEVELOPER_DIR" xcodebuild -license accept
sudo -n env "DEVELOPER_DIR=$DEVELOPER_DIR" xcodebuild -runFirstLaunch
xcodebuild -version
