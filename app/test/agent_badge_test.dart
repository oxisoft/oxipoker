import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:oxipoker/api/models.dart';
import 'package:oxipoker/api/poker.dart';
import 'package:oxipoker/main.dart' show appLocalizationsDelegates;
import 'package:oxipoker/l10n/app_localizations.dart';
import 'package:oxipoker/ui/common.dart';

void main() {
  test('agent flags are parsed from the server', () {
    expect(SeatView.fromJson({'user': 'a', 'name': 'Oxi', 'stack': 10, 'agent': true}).agent, isTrue);
    expect(SeatView.fromJson({'user': 'b', 'name': 'Ann', 'stack': 10}).agent, isFalse);
    expect(ChatMessage.fromJson({'user': 'a', 'name': 'Oxi', 'text': 'gg', 'agent': true}).agent, isTrue);
    expect(User.fromJson({'id': '1', 'username': 'oxi-agent', 'kind': 'agent'}).isAgent, isTrue);
    expect(User.fromJson({'id': '2', 'username': 'alex'}).isAgent, isFalse);
    expect(const TableSettings(name: 'x', agents: true).toJson()['agents'], isTrue);
    expect(const TableSettings(name: 'x').toJson().containsKey('agents'), isFalse);
    expect(TableSettings.fromJson({'name': 'x', 'agents': true}).agents, isTrue);
    final bank = TableSettings.fromJson({'name': 'x', 'agents': true, 'turn_time': 30, 'agent_time': 60});
    expect([bank.turnFor(agent: true), bank.turnFor(agent: false)], [90, 30]);
    expect(const TableSettings(name: 'x', agents: true, agentTime: 60).toJson()['agent_time'], 60);
    expect(const TableSettings(name: 'x', agentTime: 60).toJson().containsKey('agent_time'), isFalse);
    final t = TableEntry.fromJson({
      'id': 'T',
      'settings': {'name': 'x'},
      'players': ['Ann', 'Oxi'],
      'agents': [false, true],
    });
    expect([t.isAgent(0), t.isAgent(1), t.isAgent(2)], [false, true, false]);
    expect(TableEntry.fromJson({'id': 'T', 'settings': {'name': 'x'}, 'players': ['Ann']}).isAgent(0), isFalse);
    expect(ReplaySeat.fromJson({'seat': 1, 'name': 'Oxi', 'agent': true}).agent, isTrue);
    expect(ReplaySeat.fromJson({'seat': 0, 'name': 'Ann'}).agent, isFalse);
    expect(SngPlace.fromJson({'place': 2, 'name': 'Oxi', 'agent': true}).agent, isTrue);
  });

  testWidgets('the badge shows only for agents', (tester) async {
    await tester.pumpWidget(ProviderScope(
      child: MaterialApp(
        localizationsDelegates: appLocalizationsDelegates,
        supportedLocales: AppLocalizations.supportedLocales,
        home: const Scaffold(
          body: Column(children: [NameWithBadge('Oxi', agent: true), NameWithBadge('Ann')]),
        ),
      ),
    ));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('agent-badge')), findsOneWidget);
    expect(find.text('AI'), findsOneWidget);
    expect(find.text('Ann'), findsOneWidget);
  });
}
