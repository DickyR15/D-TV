import 'package:flutter/material.dart';

import 'back_safe_dialog.dart';
import 'playback_failure_panel.dart';
import 'ui_effects.dart';

/// Shared TV dialog whose actions remain reachable even below the viewport.
class TelevisionActionDialog extends StatelessWidget {
  const TelevisionActionDialog({
    super.key,
    required this.title,
    required this.actions,
    this.message = '',
    this.initialActionId,
    this.actionKeyPrefix = 'failure-action-',
    this.icon = Icons.tune_rounded,
    this.compact = false,
  });
  final String title;
  final String message;
  final String? initialActionId;
  final String actionKeyPrefix;
  final IconData icon;
  final List<PlaybackFailureAction> actions;

  /// Small centered window (關於 D TV): 480x360 cap instead of the
  /// wide 680x520 action panel. Chen 2027-01-01 asked for the
  /// original small about window back on Android TV.
  final bool compact;

  @override
  Widget build(BuildContext context) => BackSafeDialog(
    autofocus: false,
    // GlassSurface must sit inside Dialog: wrapping Dialog from the
    // outside receives the route's tight full-screen constraints, so
    // its tint painted a near full-screen panel behind the dialog
    // (Chen's 2027-01-01 Android TV photo). Inside, it sizes to the
    // capped panel below.
    child: Dialog(
      child: GlassSurface(
        child: ConstrainedBox(
          constraints: BoxConstraints(
            maxWidth: compact ? 480 : 680,
            maxHeight: compact ? 360 : 520,
          ),
          child: PlaybackFailurePanel(
            television: true,
            title: title,
            message: message,
            icon: icon,
            initialActionId: initialActionId,
            actions: actions,
            actionKeyPrefix: actionKeyPrefix,
          ),
        ),
      ),
    ),
  );
}
