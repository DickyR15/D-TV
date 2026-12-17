import 'package:flutter/material.dart';

import 'local_store.dart';
import 'app_layout.dart';
import 'playback_failure_panel.dart';
import 'television_action_dialog.dart';
import 'models.dart';
import 'remote_widgets.dart';
import 'widgets.dart';
import 'ui_localization.dart';

Future<void> showDramaActions(
  BuildContext context, {
  required Drama drama,
  required LocalStore store,
  VoidCallback? onContinue,
  VoidCallback? onDetails,
  bool history = false,
}) async {
  final epoch = store.profileEpoch;
  final following = store.following(drama.id);
  final choices = <(String, String, IconData)>[
    if (onDetails != null)
      ('details', '作品詳情', Icons.info_outline_rounded),
    if (onContinue != null && store.watched(drama.id) != null)
      ('continue', '繼續觀看', Icons.play_arrow_rounded),
    ('favorite', following == null ? '加入收藏' : '取消收藏', Icons.bookmark_outline),
    if (following != null && following.hasUpdates)
      ('read', '標記 ${following.updateLabel}已讀', Icons.mark_email_read_outlined),
    if (history && store.watched(drama.id) != null)
      ('removeHistory', '刪除這條觀看記錄', Icons.history_toggle_off),
  ];
  final television = AppLayout.isTelevision(context);
  final choice = await showDialog<String>(
    context: context,
    builder: (context) => television
        ? TelevisionActionDialog(
            title: uiTraditional(drama.title),
            icon: Icons.more_horiz_rounded,
            initialActionId: 'favorite',
            actionKeyPrefix: 'drama-action-',
            actions: [
              for (final (id, label, icon) in choices)
                PlaybackFailureAction(id: id, label: label, icon: icon,
                    onPressed: () => Navigator.pop(context, id)),
              PlaybackFailureAction(id: 'cancel', label: '取消', icon: Icons.arrow_back_rounded,
                  onPressed: () => Navigator.pop(context)),
            ],
          )
        : Focus(
      canRequestFocus: false,
      skipTraversal: true,
      onKeyEvent: (_, event) => RemoteActivationKeyGuard.handle(event)
          ? KeyEventResult.handled
          : KeyEventResult.ignored,
      child: SimpleDialog(
        title: Text(
          uiTraditional(drama.title),
          maxLines: 2,
          overflow: TextOverflow.ellipsis,
        ),
        children: [
          for (final entry in choices.indexed)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 8),
              child: SizedBox(
                width: double.infinity,
                child: TextButton.icon(
                  key: ValueKey('drama-action-${entry.$2.$1}'),
                  autofocus: entry.$2.$1 == 'favorite',
                  onPressed: () => Navigator.pop(context, entry.$2.$1),
                  style: TextButton.styleFrom(
                    alignment: Alignment.centerLeft,
                    minimumSize: const Size.fromHeight(52),
                    padding: const EdgeInsets.symmetric(
                      horizontal: 16,
                      vertical: 12,
                    ),
                  ),
                  icon: Icon(entry.$2.$3, size: 22),
                  label: Text(entry.$2.$2),
                ),
              ),
            ),
        ],
      ),
    ),
  );
  if (choice == null ||
      !context.mounted ||
      epoch != store.profileEpoch ||
      !store.allowsSource(drama.source)) {
    return;
  }
  switch (choice) {
    case 'details':
      onDetails?.call();
    case 'continue':
      onContinue?.call();
    case 'favorite':
      await saveUserChange(context, () => store.toggleFavorite(drama));
    case 'read':
      await saveUserChange(context, () => store.markUpdatesRead(drama.id));
    case 'removeHistory':
      await saveUserChange(context, () => store.removeHistory(drama.id));
  }
}

class DramaActionButton extends StatelessWidget {
  const DramaActionButton({
    super.key,
    required this.drama,
    required this.onPressed,
  });
  final Drama drama;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) => IconButton.filledTonal(
    key: ValueKey('drama-actions-${drama.id}'),
    tooltip: '${uiTraditional(drama.title)} · 更多操作',
    onPressed: onPressed,
    icon: const Icon(Icons.more_horiz_rounded, size: 20),
    style: IconButton.styleFrom(
      backgroundColor: Colors.black.withValues(alpha: .64),
      foregroundColor: Colors.white,
      minimumSize: const Size(40, 40),
      padding: const EdgeInsets.all(8),
      visualDensity: VisualDensity.compact,
    ),
  );
}
