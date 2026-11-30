<?php
// Feeds a log through WPSD's getMMDVMLog() line filter and getLastHeard(), the way
// mmdvmhost/functions.php does for the dashboard (newest line first), and prints
// the rows as JSON. Rendering-only fields (RSSI HTML, alias) are dropped.
require __DIR__ . '/wpsd.php';

$path = $argv[1];
// getMMDVMLog(): egrep "^M.*(from|end|watchdog|lost|fast data|timed)" | sed '/(CSBK|overflow|Downlink|Valid|Invalid|invalid)/d'
$lines = [];
foreach (file($path, FILE_IGNORE_NEW_LINES) as $l) {
    if (!preg_match('/^M.*(from|end|watchdog|lost|fast data|timed)/', $l)) continue;
    if (preg_match('/(CSBK|overflow|Downlink|Valid|Invalid|invalid)/', $l)) continue;
    $lines[] = $l;
}
$lines = array_slice($lines, -1500);
array_multisort($lines, SORT_DESC);

$out = [];
foreach (getLastHeard($lines) as $r) {
    $out[] = [
        'time' => $r[0], 'mode' => $r[1], 'call' => $r[2], 'id' => trim($r[3]),
        'target' => $r[4], 'source' => $r[5], 'duration' => $r[6],
        'loss' => $r[7], 'ber' => $r[8],
    ];
}
echo json_encode($out, JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES), "\n";
