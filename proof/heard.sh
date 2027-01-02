#!/usr/bin/env bash
# Only a proof. What the microphone's own code makes of sound as AVFoundation hands it over (heard/main.swift): a copy of it
# lets go of what it keeps to itself, and takes the sound without AVFoundation's own objects around it. So nothing here uses a
# microphone, or has macOS ask for one.
set -euo pipefail
mkdir -p heard
perl -pe '
  $n += s/private var (heard|failed): /var $1: /;
  $n += s/func captureOutput\(_ output: AVCaptureOutput, didOutput sound: CMSampleBuffer, from connection: AVCaptureConnection\)/func hears(_ sound: CMSampleBuffer)/;
  END { die "Microphone.swift is another one now\n" if $n != 3 }
' macos/Sources/Sound/Microphone.swift > heard/Microphone.swift
cp proof/heard/main.swift heard/
swiftc -o heard/heard macos/Sources/Sound/{Session,Converter}.swift heard/Microphone.swift heard/main.swift
heard/heard
