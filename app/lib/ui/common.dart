import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:intl/intl.dart';
import 'package:material_ui/material_ui.dart';

import '../api/api.dart';
import '../l10n/app_localizations.dart';
import '../state/session.dart';
import 'appearance.dart';

export 'appearance.dart';

extension L10nX on BuildContext {
  AppLocalizations get l => AppLocalizations.of(this);
}

/// The label every AI agent carries wherever a user is shown.
class AgentBadge extends StatelessWidget {
  const AgentBadge({super.key});

  @override
  Widget build(BuildContext context) => Tooltip(
        message: context.l.agentLabel,
        child: Container(
          key: const Key('agent-badge'),
          margin: const EdgeInsets.symmetric(horizontal: 4),
          padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
          decoration: BoxDecoration(color: const Color(0xFF2962FF), borderRadius: BorderRadius.circular(4)),
          child: Text(context.l.agentBadge,
              semanticsLabel: context.l.agentLabel,
              style: const TextStyle(color: Colors.white, fontSize: 10, fontWeight: FontWeight.bold)),
        ),
      );
}

/// A name followed by the agent badge when [agent] is set.
class NameWithBadge extends StatelessWidget {
  const NameWithBadge(this.name, {super.key, this.agent = false, this.style});

  final String name;
  final bool agent;
  final TextStyle? style;

  @override
  Widget build(BuildContext context) => Row(mainAxisSize: MainAxisSize.min, children: [
        Flexible(child: Text(name, overflow: TextOverflow.ellipsis, style: style)),
        if (agent) const AgentBadge(),
      ]);
}

String formatDate(BuildContext context, DateTime? t) =>
    t == null ? '' : DateFormat.yMMMd(Localizations.localeOf(context).toLanguageTag()).add_Hm().format(t);

/// Turns an error into a sentence for the player.
String errorText(AppLocalizations l, Object e) {
  if (e is! ApiException) return l.errNetwork;
  return switch (e.code) {
    'invalid_credentials' => l.errInvalidCredentials,
    'rate_limited' => l.errRateLimited,
    'invalid_code' => l.errInvalidCode,
    'challenge_expired' => l.errChallengeExpired,
    'invitation_invalid' => l.errInvitationInvalid,
    'invitation_expired' => l.errInvitationExpired,
    'invitation_used' => l.errInvitationUsed,
    'bad_username' => l.errBadUsername,
    'bad_display_name' => l.errBadDisplayName,
    'bad_password' => l.errBadPassword,
    'username_taken' => l.errUsernameTaken,
    'wrong_password' => l.errWrongPassword,
    'last_admin' => l.errLastAdmin,
    'self' => l.errSelf,
    'too_large' || 'image_too_large' => l.errTooLarge,
    'bad_image' => l.errBadImage,
    'passkey_rejected' => l.errPasskeyRejected,
    'last_sign_in_method' => l.errLastSignInMethod,
    'bad_invitation' => l.errBadInvitation,
    'bad_settings' => l.errBadSettings,
    'bad_theme' => l.errBadTheme,
    'bad_card_back' => l.errBadCardBack,
    'is_default' => l.errCardBackDefault,
    'too_many_card_backs' => l.errTooManyCardBacks,
    'busy' => l.errBusy,
    'bad_name' => l.errBadName,
    'built_in' => l.errBuiltIn,
    'totp_enabled' => l.errTotpEnabled,
    'totp_not_started' => l.errTotpNotStarted,
    'totp_not_enabled' => l.errTotpNotEnabled,
    'password_change_required' => l.errPasswordChangeRequired,
    'too_many_tables' => l.errTooManyTables,
    'too_many_passkeys' => l.errTooManyPasskeys,
    'too_many_blocks' => l.errTooManyBlocks,
    'agents_off' => l.errAgentsOff,
    'too_many_tokens' => l.errTooManyTokens,
    'agent' => l.errAgentAccount,
    'too_many_reports' => l.errTooManyReports,
    'report_self' => l.errReportSelf,
    'block_self' => l.errBlockSelf,
    'bad_report' => l.errBadReport,
    'admin_only' || 'admins_only' => l.errAdminOnly,
    'host_or_admin_only' => l.wsHostOnly,
    'not_found' => l.errNotFound,
    'media_off' => l.errMediaOff,
    'not_at_table' => l.errNotAtTable,
    'unauthenticated' => l.errUnauthenticated,
    'bad_request' || 'bad_origin' => l.errBadRequest,
    'internal' => l.errInternal,
    'ip' => l.errRateLimited,
    _ => l.errGeneric(e.code),
  };
}

/// Runs [action], shows its error in a snack bar, and signs out locally when
/// the server says the session is gone. Returns null on failure.
Future<T?> guard<T>(BuildContext context, WidgetRef ref, Future<T> Function() action) async {
  try {
    return await action();
  } catch (e) {
    if (e is ApiException && e.status == 401) {
      await ref.read(sessionProvider.notifier).expired();
      return null;
    }
    if (context.mounted) {
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(errorText(context.l, e))));
    }
    return null;
  }
}

void toast(BuildContext context, String text) =>
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));

/// A centred, width-limited card for the sign-in style screens.
class FormPage extends StatelessWidget {
  const FormPage({super.key, required this.title, required this.children, this.actions});

  final String title;
  final List<Widget> children;
  final List<Widget>? actions;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: context.palette.background,
      body: SafeArea(
        child: Center(
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(24),
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 420),
              child: Card(
                child: Padding(
                  padding: const EdgeInsets.all(24),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text('\u2660 \u2665 \u2666 \u2663',
                          key: const Key('suits'),
                          textAlign: TextAlign.center,
                          style: TextStyle(fontSize: 28, color: Theme.of(context).colorScheme.primary)),
                      const SizedBox(height: 8),
                      Text(title, textAlign: TextAlign.center, style: Theme.of(context).textTheme.headlineSmall),
                      const SizedBox(height: 24),
                      ...children,
                      if (actions != null) ...[const SizedBox(height: 8), ...actions!],
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class ErrorLine extends StatelessWidget {
  const ErrorLine(this.text, {super.key});

  final String? text;

  @override
  Widget build(BuildContext context) => text == null
      ? const SizedBox.shrink()
      : Padding(
          padding: const EdgeInsets.only(bottom: 12),
          child: Text(text!, key: const Key('form-error'), style: TextStyle(color: Theme.of(context).colorScheme.error)),
        );
}

class BusyButton extends StatelessWidget {
  const BusyButton({super.key, required this.label, required this.busy, required this.onPressed});

  final String label;
  final bool busy;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) => FilledButton(
        onPressed: busy ? null : onPressed,
        child: busy
            ? const SizedBox(height: 18, width: 18, child: CircularProgressIndicator(strokeWidth: 2))
            : Text(label),
      );
}

/// Shows a secret once (temporary password, invitation link) with a copy button.
Future<void> showSecret(BuildContext context, {required String title, required String help, required String value}) {
  final l = context.l;
  return showDialog<void>(
    context: context,
    builder: (ctx) => AlertDialog(
      title: Text(title),
      content: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
        Text(help),
        const SizedBox(height: 12),
        SelectableText(value, key: const Key('secret-value'), style: const TextStyle(fontFamily: 'monospace')),
      ]),
      actions: [
        TextButton(
          onPressed: () async {
            await Clipboard.setData(ClipboardData(text: value));
            if (ctx.mounted) toast(ctx, l.copied);
          },
          child: Text(l.copy),
        ),
        FilledButton(onPressed: () => Navigator.pop(ctx), child: Text(l.close)),
      ],
    ),
  );
}

Future<bool> confirm(BuildContext context, String text, {String? action}) async =>
    await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        content: Text(text),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: Text(ctx.l.cancel)),
          FilledButton(onPressed: () => Navigator.pop(ctx, true), child: Text(action ?? ctx.l.delete)),
        ],
      ),
    ) ??
    false;

/// Asks for one line of text; null when cancelled.
Future<String?> prompt(BuildContext context, String label, {String initial = '', bool obscure = false}) {
  final c = TextEditingController(text: initial);
  return showDialog<String>(
    context: context,
    builder: (ctx) => AlertDialog(
      content: TextField(
        key: const Key('prompt-field'),
        controller: c,
        autofocus: true,
        obscureText: obscure,
        decoration: InputDecoration(labelText: label),
        onSubmitted: (v) => Navigator.pop(ctx, v),
      ),
      actions: [
        TextButton(onPressed: () => Navigator.pop(ctx), child: Text(ctx.l.cancel)),
        FilledButton(onPressed: () => Navigator.pop(ctx, c.text), child: Text(ctx.l.save)),
      ],
    ),
  );
}
