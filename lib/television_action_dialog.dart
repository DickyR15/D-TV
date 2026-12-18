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
  });
  final String title;
  final String message;
  final String? initialActionId;
  final String actionKeyPrefix;
  final IconData icon;
  final List<PlaybackFailureAction> actions;

  @override
  Widget build(BuildContext context) => BackSafeDialog(
    autofocus: false,
    child: GlassSurface(child: Dialog(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 680, maxHeight: 520),
        child: PlaybackFailurePanel(
          television: true, title: title, message: message,
          icon: icon, initialActionId: initialActionId, actions: actions,
          actionKeyPrefix: actionKeyPrefix,
        ),
      ),
    )),
  );
}
