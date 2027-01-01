import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'app_layout.dart';
import 'local_profiles.dart';
import 'local_store.dart';
import 'ui_localization.dart';
import 'models.dart';
import 'app_build.dart';
import 'remote_widgets.dart';

class ProfilesScreen extends StatefulWidget {
  const ProfilesScreen({super.key, required this.store, this.locked = false});
  final LocalStore store;
  final bool locked;
  @override
  State<ProfilesScreen> createState() => _ProfilesScreenState();
}

class _ProfilesScreenState extends State<ProfilesScreen> {
  bool _busy = false;
  String? _error;
  final FocusNode _forceLoginFocus = FocusNode(
    debugLabel: 'force-login-setting',
  );
  final FocusNode _recoveryFocus = FocusNode(
    debugLabel: 'recovery-settings-focus',
  );
  bool _initialFocusScheduled = false;
  final Map<String, FocusNode> _profileEntryFocusNodes = {};
  final Map<String, FocusNode> _profileEditFocusNodes = {};

  FocusNode _profileEntryFocus(String id) => _profileEntryFocusNodes.putIfAbsent(
    id,
    () => FocusNode(debugLabel: 'profile-entry-$id'),
  );

  FocusNode _profileEditFocus(String id) => _profileEditFocusNodes.putIfAbsent(
    id,
    () => FocusNode(debugLabel: 'profile-edit-$id'),
  );

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_initialFocusScheduled || !AppLayout.isTelevision(context)) return;
    _initialFocusScheduled = true;
    final FocusNode? initialFocus;
    if (widget.store.configurationError != null) {
      initialFocus = _recoveryFocus;
    } else if (!widget.store.locked && widget.store.profile.admin) {
      // The force-login switch is only rendered for an unlocked administrator.
      initialFocus = _forceLoginFocus;
    } else if (widget.locked && widget.store.profiles.isNotEmpty) {
      // On the login screen, start at the first available account.
      initialFocus = _profileEntryFocus(widget.store.profiles.first.id);
    } else {
      // An unlocked non-admin can manage their own session but cannot edit
      // admin settings; focus their own selectable profile row, not the first
      // (often non-focusable) administrator row.
      initialFocus = _profileEntryFocus(widget.store.profile.id);
    }
    final focusNode = initialFocus;
    if (focusNode == null) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted &&
          focusNode.context != null &&
          focusNode.canRequestFocus) {
        focusNode.requestFocus();
      }
    });
  }

  @override
  void dispose() {
    _forceLoginFocus.dispose();
    _recoveryFocus.dispose();
    for (final node in _profileEntryFocusNodes.values) {
      node.dispose();
    }
    for (final node in _profileEditFocusNodes.values) {
      node.dispose();
    }
    super.dispose();
  }

  Future<void> _recover({bool export = false, bool reload = false}) async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      if (reload) {
        await widget.store.reload();
      } else if (export) {
        final recoveryData = await widget.store.exportRecoveryData();
        if (Platform.isAndroid) {
          // Android TV images may not include a document-picker activity.
          // Export directly through MediaStore, matching the normal settings backup.
          final saved = await const MethodChannel('duanju/device')
              .invokeMapMethod<String, dynamic>(
            'exportSettingsBackup',
            <String, dynamic>{'content': recoveryData},
          );
          if (mounted) {
            final path = saved?['path'] as String? ?? 'Download/D-TV';
            await showDialog<void>(
              context: context,
              builder: (dialogContext) => AlertDialog(
                title: const Text('原始設定匯出成功'),
                content: SelectableText(
                  '已儲存原始設定：\n$path\n\n'
                  '請從檔案管理器開啟 Download/D-TV 資料夾，'
                  '將 JSON 檔案複製到電腦儲存。',
                ),
                actions: [
                  TextButton(
                    onPressed: () {
                      Clipboard.setData(ClipboardData(text: path));
                      Navigator.of(dialogContext).pop();
                    },
                    child: const Text('複製檔案位置'),
                  ),
                  FilledButton(
                    autofocus: true,
                    onPressed: () => Navigator.of(dialogContext).pop(),
                    child: const Text('完成'),
                  ),
                ],
              ),
            );
          }
        } else {
          await FilePicker.saveFile(
            fileName: '$appSlug-recovery.json',
            bytes: Uint8List.fromList(utf8.encode(recoveryData)),
            mimeType: 'application/json',
          );
        }
      } else {
        final file = await FilePicker.pickFile(
          type: FileType.custom,
          allowedExtensions: ['json'],
        );
        if (file == null || !mounted) return;
        final size = await file.length();
        if (size == null || size > 8 * 1024 * 1024) {
          throw const FormatException('備份檔案過大或無法讀取');
        }
        final content = utf8.decode(await file.readAsBytes());
        widget.store.validateBackup(content);
        if (!mounted) return;
        final accepted = await showDialog<bool>(
          context: context,
          builder: (context) => AlertDialog(
            title: const Text('從備份還原使用者與記錄？'),
            content: const Text(
              '這份備份會取代使用者設定、收藏清單、觀看紀錄與偏好。建議先匯出目前設定。',
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(context, false),
                child: const Text('取消'),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(context, true),
                child: const Text('繼續恢復'),
              ),
            ],
          ),
        );
        if (accepted != true || !mounted) return;
        final pin = await showDialog<String>(
          context: context,
          builder: (_) => _PasswordDialog(
            name: '管理員（原設定或備份中的密碼）',
            television: AppLayout.isTelevision(context),
          ),
        );
        if (pin == null || !mounted) return;
        await widget.store.recoverBackup(content, pin: pin);
      }
    } catch (error) {
      if (mounted) setState(() => _error = error.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _switch(LocalProfile profile) async {
    if (_busy) return;
    try {
      if (profile.protected) {
        // The modal itself blocks duplicate submits. Do not show an indeterminate
        // progress bar behind it, which can also prevent TV focus transitions
        // from settling while the password dialog is open.
        final switched = await showDialog<bool>(
          context: context,
          builder: (_) => _PasswordDialog(
            name: uiTraditional(profile.name),
            television: AppLayout.isTelevision(context),
            onSubmit: (pin) =>
                widget.store.switchProfile(profile.id, pin: pin),
          ),
        );
        if (!mounted || switched != true) return;
      } else {
        setState(() {
          _busy = true;
          _error = null;
        });
        await widget.store.switchProfile(profile.id);
      }
      if (mounted) Navigator.of(context).popUntil((route) => route.isFirst);
    } catch (error) {
      if (mounted) setState(() => _error = error.toString());
    } finally {
      if (mounted && _busy) setState(() => _busy = false);
    }
  }

  Future<void> _edit([LocalProfile? profile]) async {
    await Navigator.push(
      context,
      MaterialPageRoute<void>(
        builder: (_) => ProfileEditor(store: widget.store, profile: profile),
      ),
    );
    if (mounted) setState(() {});
  }

  Future<void> _setForceLogin(bool value) async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await widget.store.setForceLogin(value);
    } catch (error) {
      if (mounted) setState(() => _error = error.toString());
    } finally {
      if (mounted) {
        setState(() => _busy = false);
        // Settings writes rebuild the list. Restore the remote-control focus
        // to this tile after the frame whether the switch was enabled or not.
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted && _forceLoginFocus.canRequestFocus) {
            _forceLoginFocus.requestFocus();
          }
        });
      }
    }
  }

  String _permissionsLabel(LocalProfile profile) {
    if (profile.admin) return '管理員 · 所有權限';
    final sources = profile.sources
        .where(SourceSite.isAvailable)
        .map((id) => uiTraditional(SourceSite.byId(id).name))
        .join(' / ');
    return sources.isEmpty ? '尚未開放站源' : '可用站源：$sources';
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: widget.store,
    builder: (_, _) => Scaffold(
      appBar: AppBar(
        title: Text(
          widget.store.configurationError != null
              ? '設定復原'
              : widget.locked
              ? '解鎖$appName'
              : '使用者管理',
        ),
      ),
      body: Center(
        child: ConstrainedBox(
          constraints: BoxConstraints(
              maxWidth: AppLayout.contentMaxWidth(
                MediaQuery.sizeOf(context).width,
                AppLayout.formFactorOf(context),
              ),
            ),
          child: ListView(
            padding: const EdgeInsets.all(20),
            children: [
              if (widget.store.configurationError != null) ...[
                Text('需要還原本機設定', style: Theme.of(context).textTheme.titleLarge),
                const SizedBox(height: 12),
                Text(uiTraditional(widget.store.configurationError!)),
                const SizedBox(height: 12),
                FilledButton.icon(
                  key: const ValueKey('profiles-recovery-restore'),
                  focusNode: _recoveryFocus,
                  onPressed: _busy ? null : () => _recover(),
                  icon: const Icon(Icons.restore_rounded),
                  label: const Text('從備份恢復'),
                ),
                OutlinedButton(
                  onPressed: _busy ? null : () => _recover(export: true),
                  child: const Text('匯出原始設定'),
                ),
                TextButton(
                  onPressed: _busy ? null : () => _recover(reload: true),
                  child: const Text('重新讀取設定'),
                ),
              ] else ...[
                Text(
                  widget.locked
                      ? '選擇使用者並輸入密碼'
                      : '目前使用者：${uiTraditional(widget.store.profile.name)}',
                  style: Theme.of(context).textTheme.titleLarge,
                ),
                const SizedBox(height: 8),
                const Text('各使用者的收藏清單與觀看紀錄獨立儲存。'),
                if (!widget.store.locked && widget.store.profile.admin) ...[
                  const SizedBox(height: 12),
                  SwitchListTile(
                    key: const ValueKey('force-login-setting'),
                    focusNode: _forceLoginFocus,
                    contentPadding: EdgeInsets.zero,
                    title: const Text('啟動時需要登入'),
                    subtitle: Text(
                      widget.store.forceLogin
                          ? '每次開啟應用程式時，先解鎖目前受保護的使用者'
                          : '保留密碼，僅切換使用者或手動鎖定時驗證',
                    ),
                    value: widget.store.forceLogin,
                    // Keep the tile focusable during the asynchronous write.
                    // The handler ignores additional presses while busy.
                    onChanged: _setForceLogin,
                  ),
                ],
              ],
              if (_busy)
                const Padding(
                  padding: EdgeInsets.all(16),
                  child: LinearProgressIndicator(),
                ),
              if (_error != null)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 12),
                  child: Text(
                    uiTraditional(_error!),
                    style: TextStyle(
                      color: Theme.of(context).colorScheme.error,
                    ),
                  ),
                ),
              const SizedBox(height: 16),
              for (final profile
                  in widget.store.configurationError == null
                      ? widget.store.profiles
                      : <LocalProfile>[])
                Card(
                  child: FocusTraversalGroup(
                    policy: OrderedTraversalPolicy(),
                    child: Row(
                      children: [
                        Expanded(
                          child: FocusTraversalOrder(
                            order: const NumericFocusOrder(1),
                            child: InkWell(
                              key: ValueKey('profile-open-${profile.id}'),
                              focusNode: _profileEntryFocus(profile.id),
                              canRequestFocus:
                                  widget.store.locked || !widget.store.profile.admin,
                              borderRadius: BorderRadius.circular(12),
                              onTap: _busy ||
                                      (!widget.store.locked &&
                                          widget.store.profile.admin)
                                  ? null
                                  : () => _switch(profile),
                              child: Padding(
                                padding: const EdgeInsets.fromLTRB(16, 14, 8, 14),
                                child: Row(
                                  children: [
                                    Icon(
                                      profile.admin
                                          ? Icons.admin_panel_settings_outlined
                                          : Icons.person_outline,
                                    ),
                                    const SizedBox(width: 16),
                                    Expanded(
                                      child: Column(
                                        crossAxisAlignment: CrossAxisAlignment.start,
                                        children: [
                                          Text(uiTraditional(profile.name)),
                                          const SizedBox(height: 4),
                                          Text(
                                            _permissionsLabel(profile),
                                            style: Theme.of(context).textTheme.bodySmall,
                                          ),
                                        ],
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                            ),
                          ),
                        ),
                        if (!widget.store.locked && widget.store.profile.admin)
                          Padding(
                            padding: const EdgeInsets.only(right: 8),
                            child: FocusTraversalOrder(
                              order: const NumericFocusOrder(2),
                              child: IconButton(
                                key: ValueKey('profile-edit-${profile.id}'),
                                focusNode: _profileEditFocus(profile.id),
                                tooltip: '編輯使用者',
                                onPressed: _busy ? null : () => _edit(profile),
                                icon: const Icon(Icons.edit_outlined),
                              ),
                            ),
                          )
                        else
                          Padding(
                            padding: const EdgeInsets.only(right: 16),
                            child: Icon(
                              profile.protected
                                  ? Icons.lock_outline
                                  : Icons.chevron_right,
                            ),
                          ),
                      ],
                    ),
                  ),
                ),
              if (!widget.store.locked && widget.store.profile.admin) ...[
                const SizedBox(height: 16),
                FilledButton.icon(
                  onPressed: _busy ? null : () => _edit(),
                  icon: const Icon(Icons.person_add_outlined),
                  label: const Text('新增使用者'),
                ),
              ],
              if (!widget.store.locked && widget.store.profile.protected)
                TextButton.icon(
                  onPressed: () {
                    Navigator.of(context).popUntil((route) => route.isFirst);
                    widget.store.lock();
                  },
                  icon: const Icon(Icons.lock_outline),
                  label: const Text('鎖定目前使用者'),
                ),
            ],
          ),
        ),
      ),
    ),
  );
}

class _PasswordDialog extends StatefulWidget {
  const _PasswordDialog({
    required this.name,
    this.television = false,
    this.onSubmit,
  });
  final String name;
  final bool television;
  final Future<void> Function(String pin)? onSubmit;
  @override
  State<_PasswordDialog> createState() => _PasswordDialogState();
}

class _PasswordDialogState extends State<_PasswordDialog> {
  final _pin = TextEditingController();
  final FocusNode _pinFocus = FocusNode(debugLabel: 'profile-password-input');
  final FocusNode _cancelFocus = FocusNode(debugLabel: 'profile-password-cancel');
  final FocusNode _loginFocus = FocusNode(debugLabel: 'profile-password-submit');
  bool _submitting = false;
  String? _submitError;
  bool _initialKeyboardScheduled = false;
  Animation<double>? _routeAnimation;

  // Capture the layout from ProfilesScreen before opening the root-navigator
  // dialog. This keeps Android TV's two-step keyboard/登入 flow deterministic.
  bool get _television => widget.television || AppLayout.isTelevision(context);

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_initialKeyboardScheduled) return;
    _initialKeyboardScheduled = true;
    // A desktop window can finish presenting the modal after its first frame.
    // Request focus again when the route is fully visible so the first physical
    // keypress goes into the password field rather than activating the dialog.
    _routeAnimation = ModalRoute.of(context)?.animation;
    _routeAnimation?.addStatusListener(_onRouteAnimationStatus);
    WidgetsBinding.instance.addPostFrameCallback((_) => _requestPasswordKeyboard());
  }

  void _onRouteAnimationStatus(AnimationStatus status) {
    if (status != AnimationStatus.completed) return;
    WidgetsBinding.instance.addPostFrameCallback((_) => _requestPasswordKeyboard());
  }

  void _requestPasswordKeyboard() {
    if (_submitting || !mounted) return;
    if (!_pinFocus.hasPrimaryFocus) {
      FocusScope.of(context).requestFocus(_pinFocus);
    }
    if (!_television) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || _submitting || !_pinFocus.hasPrimaryFocus) return;
      unawaited(SystemChannels.textInput.invokeMethod<void>('TextInput.show'));
    });
  }

  void _completePasswordEntry() {
    if (!_television) {
      unawaited(_submit());
      return;
    }
    unawaited(SystemChannels.textInput.invokeMethod<void>('TextInput.hide'));
    // Let the IME's done/confirm event finish before moving focus. Otherwise
    // Android TV can deliver that same activation to the newly focused 登入
    // button and submit immediately, skipping the explicit second confirmation.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || _submitting) return;
      _loginFocus.requestFocus();
    });
  }

  Future<void> _submit() async {
    if (_submitting) return;
    final submit = widget.onSubmit;
    if (submit == null) {
      Navigator.pop(context, _pin.text);
      return;
    }

    setState(() {
      _submitting = true;
      _submitError = null;
    });
    try {
      await submit(_pin.text);
      if (mounted) Navigator.pop(context, true);
    } catch (error) {
      if (!mounted) return;
      final message = error
          .toString()
          .replaceFirst(RegExp(r'^Bad state:\s*'), '')
          .trim();
      setState(() {
        _submitting = false;
        _submitError = message.isEmpty
            ? '登入失敗，請重新輸入密碼'
            : uiTraditional(message);
        _pin.clear();
      });
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) {
          _pinFocus.requestFocus();
          _requestPasswordKeyboard();
        }
      });
    } finally {
      if (mounted && _submitting) {
        setState(() => _submitting = false);
      }
    }
  }

  KeyEventResult _pinKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowDown) {
      _completePasswordEntry();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  KeyEventResult _actionKey(
    KeyEvent event, {
    required FocusNode left,
    required FocusNode right,
  }) {
    if (event is! KeyDownEvent && event is! KeyRepeatEvent) {
      return KeyEventResult.ignored;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowUp) {
      _requestPasswordKeyboard();
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowLeft) {
      left.requestFocus();
      return KeyEventResult.handled;
    }
    if (event.logicalKey == LogicalKeyboardKey.arrowRight) {
      right.requestFocus();
      return KeyEventResult.handled;
    }
    return KeyEventResult.ignored;
  }

  @override
  void dispose() {
    _routeAnimation?.removeStatusListener(_onRouteAnimationStatus);
    _pin.dispose();
    _pinFocus.dispose();
    _cancelFocus.dispose();
    _loginFocus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => FocusTraversalGroup(
    policy: OrderedTraversalPolicy(),
    child: AlertDialog(
      title: Text('登入 ${widget.name}'),
      content: FocusTraversalOrder(
        order: const NumericFocusOrder(1),
        child: Focus(
          canRequestFocus: false,
          skipTraversal: true,
          onKeyEvent: _pinKey,
          child: TextField(
            key: const ValueKey('profile-password-input'),
            controller: _pin,
            focusNode: _pinFocus,
            autofocus: true,
            enabled: !_submitting,
            onTap: _requestPasswordKeyboard,
            obscureText: true,
            textInputAction: TextInputAction.done,
            decoration: InputDecoration(
              labelText: '密碼',
              errorText: _submitError,
            ),
            onChanged: (_) {
              if (_submitError != null) {
                setState(() => _submitError = null);
              }
            },
            onSubmitted: (_) {
              if (_television) {
                _completePasswordEntry();
              } else {
                unawaited(_submit());
              }
            },
          ),
        ),
      ),
      actions: [
        FocusTraversalOrder(
          order: const NumericFocusOrder(2),
          child: Focus(
            canRequestFocus: false,
            skipTraversal: true,
            onKeyEvent: (node, event) => _actionKey(
              event,
              left: _cancelFocus,
              right: _loginFocus,
            ),
            child: TextButton(
              key: const ValueKey('profile-password-cancel'),
              focusNode: _cancelFocus,
              onPressed: _submitting ? null : () => Navigator.pop(context),
              child: const Text('取消'),
            ),
          ),
        ),
        FocusTraversalOrder(
          order: const NumericFocusOrder(3),
          child: Focus(
            canRequestFocus: false,
            skipTraversal: true,
            onKeyEvent: (node, event) => _actionKey(
              event,
              left: _cancelFocus,
              right: _loginFocus,
            ),
            child: FilledButton(
              key: const ValueKey('profile-password-submit'),
              focusNode: _loginFocus,
              autofocus: false,
              onPressed: _submitting ? null : _submit,
              child: const Text('登入'),
            ),
          ),
        ),
      ],
    ),
  );
}

class ProfileEditor extends StatefulWidget {
  const ProfileEditor({super.key, required this.store, this.profile});
  final LocalStore store;
  final LocalProfile? profile;
  @override
  State<ProfileEditor> createState() => _ProfileEditorState();
}

class _ProfileEditorState extends State<ProfileEditor> {
  late final _name = TextEditingController(text: widget.profile?.name ?? '');
  final _pin = TextEditingController(), _confirm = TextEditingController();
  final _currentPin = TextEditingController();
  final _nameFocus = FocusNode(debugLabel: 'profile-editor-name');
  final _currentPinFocus = FocusNode(debugLabel: 'profile-editor-current-pin');
  final _pinFocus = FocusNode(debugLabel: 'profile-editor-pin');
  final _confirmPinFocus = FocusNode(debugLabel: 'profile-editor-confirm-pin');
  late final _sources =
      (widget.profile?.sources ??
              widget.store.sources.map((s) => s.id).toList())
          .toSet();
  late bool _download = widget.profile?.download ?? false;
  bool _clearPin = false, _busy = false;
  String? _error;
  @override
  void dispose() {
    _name.dispose();
    _pin.dispose();
    _confirm.dispose();
    _currentPin.dispose();
    _nameFocus.dispose();
    _currentPinFocus.dispose();
    _pinFocus.dispose();
    _confirmPinFocus.dispose();
    super.dispose();
  }

  void _focusEditorField(FocusNode node) {
    if (node.canRequestFocus) node.requestFocus();
  }

  Future<void> _save() async {
    setState(() {
      _error = null;
      _busy = true;
    });
    try {
      if (_pin.text != _confirm.text) throw StateError('兩次輸入的密碼不一致');
      await widget.store.saveProfile(
        id: widget.profile?.id,
        name: _name.text,
        sources: _sources.toList(),
        download: _download,
        currentPin: _currentPin.text.isEmpty ? null : _currentPin.text,
        pin: _clearPin
            ? ''
            : _pin.text.isEmpty
            ? null
            : _pin.text,
      );
      if (mounted) Navigator.pop(context);
    } catch (error) {
      if (mounted) setState(() => _error = error.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _delete() async {
    final yes = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('刪除此使用者？'),
        content: const Text('會同時刪除該使用者的收藏清單與觀看紀錄。'),
        actions: [
          TextButton(
            autofocus: AppLayout.isTelevision(context),
            onPressed: () => Navigator.pop(context, false),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('刪除'),
          ),
        ],
      ),
    );
    if (yes != true || !mounted) return;
    try {
      await widget.store.deleteProfile(widget.profile!.id);
      if (mounted) Navigator.pop(context);
    } catch (error) {
      if (mounted) setState(() => _error = error.toString());
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: Text(widget.profile == null ? '新增使用者' : '編輯使用者')),
    body: RemoteTextInput(
      child: FocusTraversalGroup(
        policy: OrderedTraversalPolicy(),
        child: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 640),
          child: TvFixedList(
          padding: const EdgeInsets.all(20),
          children: [
            FocusTraversalOrder(
              order: const NumericFocusOrder(1),
              child: TextField(
                key: const ValueKey('profile-editor-name'),
                controller: _name,
                focusNode: _nameFocus,
                autofocus: AppLayout.isTelevision(context),
                maxLength: 40,
                textInputAction: TextInputAction.next,
                onSubmitted: (_) => _focusEditorField(
                  widget.profile?.admin == true && widget.profile?.protected == true
                      ? _currentPinFocus
                      : _pinFocus,
                ),
                decoration: const InputDecoration(labelText: '使用者名稱'),
              ),
            ),
            if (widget.profile?.admin == true && widget.profile?.protected == true) ...[
              FocusTraversalOrder(
                order: const NumericFocusOrder(2),
                child: TextField(
                  key: const ValueKey('profile-editor-current-pin'),
                  controller: _currentPin,
                  focusNode: _currentPinFocus,
                  obscureText: true,
                  textInputAction: TextInputAction.next,
                  onSubmitted: (_) => _focusEditorField(_pinFocus),
                  decoration: const InputDecoration(
                    labelText: '目前管理員密碼',
                    helperText: '變更管理員密碼前，請先輸入目前密碼',
                  ),
                ),
              ),
              const SizedBox(height: 12),
            ],
            FocusTraversalOrder(
              order: NumericFocusOrder(
                widget.profile?.admin == true && widget.profile?.protected == true
                    ? 3
                    : 2,
              ),
              child: TextField(
                key: const ValueKey('profile-editor-pin'),
                controller: _pin,
                focusNode: _pinFocus,
                obscureText: true,
                textInputAction: TextInputAction.next,
                onSubmitted: (_) => _focusEditorField(_confirmPinFocus),
                decoration: const InputDecoration(
                  labelText: '設定密碼（至少 6 位）',
                  helperText: '留空保留原密碼',
                ),
              ),
            ),
            const SizedBox(height: 12),
            FocusTraversalOrder(
              order: NumericFocusOrder(
                widget.profile?.admin == true && widget.profile?.protected == true
                    ? 4
                    : 3,
              ),
              child: TextField(
                key: const ValueKey('profile-editor-confirm-pin'),
                controller: _confirm,
                focusNode: _confirmPinFocus,
                obscureText: true,
                textInputAction: TextInputAction.done,
                onSubmitted: (_) {
                  if (!_busy) _save();
                },
                decoration: const InputDecoration(labelText: '再次輸入密碼'),
              ),
            ),
            if (widget.profile?.protected == true &&
                widget.profile?.admin != true)
              CheckboxListTile(
                contentPadding: EdgeInsets.zero,
                title: const Text('取消此使用者密碼'),
                value: _clearPin,
                onChanged: (v) => setState(() => _clearPin = v!),
              ),
            if (widget.profile?.admin == true) ...[
              const SizedBox(height: 12),
              const Text(
                '忘記管理員密碼無法找回，需清除 D TV 本機設定資料後重新下載安裝；這會一併清除收藏、觀看紀錄及偏好設定。',
              ),
            ],
            const SizedBox(height: 20),
            if (widget.profile?.admin != true) ...[
              Text('允許使用的站源', style: Theme.of(context).textTheme.titleMedium),
              if (!widget.store.administratorPasswordConfigured)
                const Padding(
                  padding: EdgeInsets.only(bottom: 8),
                  child: Text('設定管理員密碼後，才能將進階站源授予其他使用者。'),
                ),
              for (final source in (widget.store.administratorPasswordConfigured
                  ? SourceSite.values
                  : SourceSite.primaryValues))
                CheckboxListTile(
                  key: ValueKey('profile-source-${source.id}'),
                  contentPadding: EdgeInsets.zero,
                  controlAffinity: ListTileControlAffinity.leading,
                  title: Text(uiTraditional(source.name)),
                  value: _sources.contains(source.id),
                  onChanged: (value) {
                    setState(() {
                      if (value == true) {
                        _sources.add(source.id);
                      } else {
                        _sources.remove(source.id);
                      }
                    });
                  },
                ),
            ] else
              const Text('管理員可存取全部站源及功能。建立其他使用者前，請先設定管理員密碼。'),
            if (_error != null)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 12),
                child: Text(
                  uiTraditional(_error!),
                  style: TextStyle(color: Theme.of(context).colorScheme.error),
                ),
              ),
            const SizedBox(height: 24),
            FilledButton(
              key: const ValueKey('profile-editor-save'),
              autofocus: false,
              onPressed: _busy ? null : _save,
              child: Text(_busy ? '正在儲存…' : '儲存'),
            ),
            if (widget.profile != null && !widget.profile!.admin)
              TextButton(
                onPressed: _busy ? null : _delete,
                child: const Text('刪除使用者'),
              ),
          ],
          ),
        ),
      ),
    ),
    ),
  );
}
