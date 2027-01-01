import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:hgtv/widgets.dart';

void main() {
  test('chaoliu landscape covers crop to the front-cover half', () {
    // Left half is back cover / studio logo; centre crop made
    // same-series works look like duplicated posters.
    expect(coverAlignmentForSource('chaoliu'), const Alignment(0.72, 0));
    expect(coverAlignmentForSource('missav'), Alignment.center);
    expect(coverAlignmentForSource('keke'), Alignment.center);
  });
}
