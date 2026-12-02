package llmassist

import "testing"

func TestTickCodeMarksShapeAndLeavesBareWords(t *testing.T) {
	src := "Штатный wb-mqtt-serial пишет на 127.0.0.1:18884 в /run/wb-mqtt-lab/state.json.\n" +
		"snmpget сравнивает pass_persist, скрипт test10.sh не трогает wb-rules.\n" +
		"Modbus, TCP и Python остаются текстом. Регистр 01/02/03/04 тоже код, а 12/03 нет.\n" +
		"Уже `wb-rules` и **pass_persist** второй раз не оборачиваются. что-то тоже нет."
	got, n := TickCode(src)
	want := "Штатный `wb-mqtt-serial` пишет на `127.0.0.1:18884` в `/run/wb-mqtt-lab/state.json`.\n" +
		"snmpget сравнивает `pass_persist`, скрипт `test10.sh` не трогает `wb-rules`.\n" +
		"Modbus, TCP и Python остаются текстом. Регистр `01/02/03/04` тоже код, а 12/03 нет.\n" +
		"Уже `wb-rules` и **pass_persist** второй раз не оборачиваются. что-то тоже нет."
	if got != want || n != 7 {
		t.Fatalf("n=%d\n%s", n, got)
	}
}

func TestTickCodeSkipsFencedBlocks(t *testing.T) {
	src := "до test10.sh\n```\nwb-rules\n```\nпосле host/source.py"
	got, n := TickCode(src)
	want := "до `test10.sh`\n```\nwb-rules\n```\nпосле `host/source.py`"
	if got != want || n != 2 {
		t.Fatalf("n=%d\n%s", n, got)
	}
}
