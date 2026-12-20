import 'dart:async';
import 'dart:convert';
import 'dart:math';
import 'dart:io';

import 'package:background_downloader/background_downloader.dart';
import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart' show AppLifecycleListener, AppLifecycleState, WidgetsBinding;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:logging/logging.dart';
import 'package:path_provider/path_provider.dart';
import 'package:photo_manager/photo_manager.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api/client.dart';
import '../auth/auth.dart';
import '../i18n.dart';
import 'continued.dart';
import 'upload_task.dart';

final _log = Logger('backup');

enum BackupPhase {
  /// Album sync is turned off.
  off,

  /// The user hasn't allowed access to the photo library.
  noPermission,

  /// Reading the phone's library.
  scanning,
  uploading,

  /// "Only on Wi-Fi" is on and the phone isn't on Wi-Fi; queued uploads wait for it.
  waitingWifi,

  /// Everything is on the server.
  done,

  /// Stopped by an error (see [BackupState.message]); tries again later.
  error,
}

class BackupState {
  const BackupState({
    this.enabled = false,
    this.videos = true,
    this.wifiOnly = true,
    this.deviceName = '',
    this.phase = BackupPhase.off,
    this.total = 0,
    this.synced = 0,
    this.pending = 0,
    this.queued = 0,
    this.failed = 0,
    this.current,
    this.currentProgress = 0,
    this.eta,
    this.message,
    this.noRoomFor,
    this.lowPower = false,
    this.downloading = false,
    this.paused = false,
  });

  final bool enabled;

  /// Also upload videos.
  final bool videos;
  final bool wifiOnly;

  /// What the user calls this phone's backup ("Mom's iPhone backup"): the server saves the photos in a folder
  /// and an album with this name. Empty: the server's own default place.
  final String deviceName;
  final BackupPhase phase;

  /// Photos (and videos) on the phone that sync covers.
  final int total;
  final int synced;

  /// Not on the server yet.
  final int pending;

  /// Handed to the system's background upload queue (part of [pending]).
  final int queued;

  /// Skipped: unsupported type, or the file couldn't be read (e.g. still in iCloud).
  final int failed;

  /// File name being uploaded.
  final String? current;

  /// 0–1 for the current file.
  final double currentProgress;

  /// Estimated time left; null until the upload speed is known.
  final Duration? eta;

  /// Error message (a Chinese source string for `t()`).
  final String? message;

  /// A big file the server has no room for (its disk is too full); it is tried again later.
  final String? noRoomFor;

  /// Low Power Mode is on: iOS pauses syncing in the background.
  final bool lowPower;

  /// The current file is still coming down from iCloud (not going up yet).
  final bool downloading;

  /// Paused from the settings until resumed (or the app starts again).
  final bool paused;

  BackupState copyWith({
    bool? enabled,
    bool? videos,
    bool? wifiOnly,
    String? deviceName,
    BackupPhase? phase,
    int? total,
    int? synced,
    int? pending,
    int? queued,
    int? failed,
    String? current,
    bool clearCurrent = false,
    double? currentProgress,
    Duration? eta,
    bool clearEta = false,
    String? message,
    String? noRoomFor,
    bool clearNoRoom = false,
    bool? lowPower,
    bool? downloading,
    bool? paused,
  }) => BackupState(
    enabled: enabled ?? this.enabled,
    videos: videos ?? this.videos,
    wifiOnly: wifiOnly ?? this.wifiOnly,
    deviceName: deviceName ?? this.deviceName,
    phase: phase ?? this.phase,
    total: total ?? this.total,
    synced: synced ?? this.synced,
    pending: pending ?? this.pending,
    queued: queued ?? this.queued,
    failed: failed ?? this.failed,
    current: clearCurrent ? null : (current ?? this.current),
    currentProgress: currentProgress ?? this.currentProgress,
    eta: clearEta ? null : (eta ?? this.eta),
    message: message,
    noRoomFor: clearNoRoom ? null : (noRoomFor ?? this.noRoomFor),
    lowPower: lowPower ?? this.lowPower,
    downloading: downloading ?? this.downloading,
    paused: paused ?? this.paused,
  );
}

/// Estimates the time left: bytes still to send (queued files exactly, the rest from average
/// photo and video sizes) divided by the overall upload rate, smoothed so one slow moment
/// doesn't swing the estimate. Several files upload at once, so the rate is measured over
/// all of them together.
class EtaEstimator {
  double? _bytesPerSecond;
  int? _lastBytes;
  DateTime? _lastAt;
  int _photoBytes = 0, _photos = 0, _videoBytes = 0, _videos = 0;

  /// Sizes seen so far (when a file is queued), for estimating files not queued yet.
  void size({required int bytes, required bool video}) {
    if (video) {
      _videoBytes += bytes;
      _videos++;
    } else {
      _photoBytes += bytes;
      _photos++;
    }
  }

  /// Total bytes sent so far, at [now].
  void sample(int sentBytes, DateTime now) {
    final lastAt = _lastAt, lastBytes = _lastBytes;
    if (lastAt == null || lastBytes == null || sentBytes < lastBytes) {
      _lastAt = now;
      _lastBytes = sentBytes;
      return;
    }
    final ms = now.difference(lastAt).inMilliseconds;
    if (ms < 1000) return;
    final speed = (sentBytes - lastBytes) * 1000 / ms;
    _bytesPerSecond = _bytesPerSecond == null ? speed : _bytesPerSecond! * 0.7 + speed * 0.3;
    _lastAt = now;
    _lastBytes = sentBytes;
  }

  double get averagePhoto =>
      _photos > 0 ? _photoBytes / _photos : (_videos > 0 ? _videoBytes / _videos / 10 : 3e6);
  double get averageVideo => _videos > 0 ? _videoBytes / _videos : averagePhoto * 10;

  Duration? estimate({required int queuedBytesLeft, required int photosLeft, required int videosLeft}) {
    final speed = _bytesPerSecond;
    if (speed == null || speed <= 0) return null;
    final bytes = queuedBytesLeft + photosLeft * averagePhoto + videosLeft * averageVideo;
    return Duration(seconds: (bytes / speed).ceil());
  }
}

final backupProvider = NotifierProvider<BackupNotifier, BackupState>(BackupNotifier.new);

/// Album sync. Photos are copied out of the library into the app's own storage and handed to
/// the system as background uploads (see [backupTask]): iOS and Android keep sending them while
/// the app is in the background or suspended. Whenever the app gets time to run (opened,
/// brought back, or woken in the background when uploads finish) the queue is topped up, so
/// the uploads keep going until the library is on the server.
///
/// What has been uploaded is remembered per server and account (by the phone's photo ID); the
/// server also recognizes files it already has, so nothing is stored twice.
class BackupNotifier extends Notifier<BackupState> {
  /// Per server and account: signing in somewhere else never starts uploading by itself.
  static const _kEnabled = 'backup.enabled';
  static const _kVideos = 'backup.videos';
  static const _kLeft = 'backup.left';
  static const _kNotified = 'backup.notified';
  static const _kWifiOnly = 'backup.wifi_only';
  static const _kDeviceName = 'backup.device_name';

  /// Per server and account: the big files being sent in pieces.
  static const _kChunked = 'backup.chunked';

  /// Queue size: how many files (and bytes) wait in the system queue at once. Big enough to
  /// keep uploading for a long while in the background, small enough not to fill the phone.
  static const _maxQueued = 300;
  static const _maxQueuedBytes = 4 << 30;

  /// Big files sent in pieces at the same time. Their copies share the [_maxQueuedBytes]
  /// budget, except that one file bigger than all of it may go alone.
  static const _maxChunked = 2;

  /// Runs [each] over [items] with [workers] going at once; [each] returns false to stop all.
  static Future<void> _inParallel<T>(Iterable<T> items, int workers, Future<bool> Function(T) each) async {
    final it = items.iterator;
    var stop = false;
    Future<void> worker() async {
      while (!stop && it.moveNext()) {
        if (!await each(it.current)) stop = true;
      }
    }

    await Future.wait([for (var i = 0; i < workers; i++) worker()]);
  }

  /// Originals fetched from iCloud at the same time (most of the wait is iCloud's, not ours).
  static const _cloudWorkers = 4;

  /// What is already on the phone first (a second or two each), then what is only in iCloud,
  /// more at a time: a slow iCloud download no longer holds up photos that are right there.
  Future<void> _localFirst(
    List<AssetEntity> items,
    bool Function() going,
    Future<bool> Function(AssetEntity) each,
  ) async {
    // In order, a few at a time. (Checking first which photos are on the phone took a request
    // to the photo library per photo, which crawled when iOS was busy with iCloud.) While iCloud
    // sends nothing ([_cloudPaused]) the pass ends: what is left waits for the next one.
    var done = 0;
    final started = DateTime.now();
    final progress = Timer.periodic(const Duration(seconds: 30), (_) {
      final fetching = _partial.values.where((f) => f < 0.5).length;
      _log.info(
        'working: $done of ${items.length} handled in ${DateTime.now().difference(started).inSeconds} s, '
        '$fetching coming down from iCloud${_cloudPaused ? ', iCloud paused' : ''}',
      );
    });
    try {
      await _inParallel(items, _cloudWorkers, (a) async {
        if (!going() || _cloudPaused) return false;
        final go = await each(a);
        done++;
        return go;
      });
    } finally {
      progress.cancel();
    }
  }

  /// Time to spend copying files when woken in the background (iOS allows about 30 s).
  static const _backgroundBudget = Duration(seconds: 20);

  SharedPreferences? _prefs;
  final Map<String, QueuedAsset> _queued = {};

  /// Big files sent in pieces, by photo ID, and the piece tasks in the system queue
  /// (task ID → photo ID).
  final Map<String, ChunkedUpload> _chunked = {};
  final Map<String, String> _chunkTasks = {};

  /// Big files from older builds, queued as one request, to continue in pieces.
  final List<ChunkedUpload> _converted = [];

  /// Big files skipped while both piece slots are busy (copied again once one frees up).
  final Set<String> _deferred = {};

  /// Photos that couldn't be read (still in iCloud without a connection) during this run.
  final Set<String> _unreadable = {};
  final _eta = EtaEstimator();
  int _sentBytes = 0;
  int _photosLeft = 0, _videosLeft = 0;
  Set<String>? _doneCache;
  bool _ready = false;
  bool _refilling = false;
  bool _again = false;
  bool _watching = false;

  /// Uploading by itself while the app runs in the background (see [ContinuedSync]).
  bool _direct = false;
  late final _cont = ContinuedSync(onStarted: _maybeDirect, onExpired: _continuedExpired);
  late final _night = OvernightSync(
    onStarted: () {
      _slow.clear(); // more time for big originals now: the phone is charging
      _maybeDirect();
    },
    onExpired: _continuedExpired,
  );

  /// iOS lets the app keep working in the background: the live sync, or the overnight job.
  bool get _bgActive => _cont.active || _night.active || _fresh.going;

  /// A short wake from iOS (background app refresh): the server is checked, what fits in the
  /// time is uploaded, and a notification asks to open the app if much is left.
  late final _fresh = RefreshSync(onStarted: () => unawaited(_onRefresh()), onExpired: _continuedExpired);

  // Recovery: every loop remembers the generation it started in and stops when it changes, so a
  // loop stuck on a call that never returns can be replaced (see [_checkStuck]).
  int _gen = 0;
  DateTime _lastActivity = DateTime.now();
  Timer? _watchdog;
  Timer? _retry;
  void _alive() => _lastActivity = DateTime.now();

  /// What is uploaded is saved a few seconds later, in one go (the list has an entry per photo:
  /// saving it after every upload was slow with a big library).
  Timer? _saveTimer;

  /// The phone's library, read again only when it changed (or after a while): 25 000 items take
  /// seconds to list.
  List<AssetEntity>? _assets;
  DateTime? _assetsAt;
  bool _assetsStale = true;

  /// Originals that took too long to come down from iCloud this time; tried again (with more
  /// time) when the app is opened or the overnight job runs.
  final Set<String> _slow = {};

  /// iCloud downloads that timed out in a row in the background: iOS pauses iCloud Photos in
  /// Low Power Mode (and sometimes on its own), and then no original comes down at all.
  int _icloudStalls = 0;

  /// After a few in a row: no iCloud downloads for a while, only what is on the phone. Trying
  /// meanwhile only makes everything wait (and iOS end the background task as stalled).
  DateTime _cloudPausedUntil = DateTime(0);
  bool get _cloudPaused => DateTime.now().isBefore(_cloudPausedUntil);

  void _noteIcloud({required bool ok}) {
    if (ok) {
      _icloudStalls = 0;
      return;
    }
    if (++_icloudStalls < 3 || _cloudPaused) return;
    _icloudStalls = 0;
    _cloudPausedUntil = DateTime.now().add(const Duration(minutes: 10));
    _log.info(
      'iCloud is not sending originals${_lowPower ? ' (Low Power Mode)' : ''}: '
      'only photos on the phone for 10 min',
    );
  }

  /// Low Power Mode is on: iOS pauses background work (shown in the settings).
  bool _lowPower = false;
  StreamSubscription<TaskUpdate>? _updates;
  StreamSubscription<List<ConnectivityResult>>? _connectivity;

  @override
  BackupState build() {
    // Leaving the app (or locking the phone): keep uploading while iOS lets the app run.
    final lifecycle = AppLifecycleListener(
      onInactive: () {
        unawaited(_flushDone());
        _askToContinue(leaving: true);
      },
      // Back in the app: what was put off is tried again. Right after launch the app may not
      // count as "in front" yet, so the background task is asked for again too.
      onResume: () {
        // Opened: the next time sync can continue in the background deserves a notification again
        unawaited(_p.then((p) => p.remove(_kNotified)));
        _slow.clear();
        _unreadable.clear();
        _cloudPausedUntil = DateTime(0);
        _assetsStale = true; // photos taken meanwhile
        unawaited(_checkLowPower());
        // Back after iOS suspended the app mid-sync (or launched it in the background with the
        // phone locked, where photo library calls may never answer): whatever it was waiting on
        // is stale
        final quiet = DateTime.now().difference(_lastActivity);
        _log.info('app opened (quiet for ${quiet.inSeconds} s)');
        final stale = (_refilling || _direct) && quiet > const Duration(seconds: 45);
        final neverRead = state.enabled && state.total == 0 && quiet > const Duration(seconds: 20);
        if (stale || neverRead) _restart('back in the app after ${quiet.inSeconds} s');
        _askToContinue();
        start();
      },
      onHide: () {
        _log.info('app left');
        unawaited(_flushDone());
        _maybeDirect();
      },
    );
    ref.onDispose(() {
      _updates?.cancel();
      _connectivity?.cancel();
      _watchdog?.cancel();
      _retry?.cancel();
      lifecycle.dispose();
    });
    // Runs while signed in; stops on sign-out.
    ref.listen(authProvider.select((s) => s.status), (_, status) {
      if (status == AuthStatus.signedIn) {
        unawaited(_switchAccount());
      } else if (status == AuthStatus.signedOut) {
        _cancelAll();
        _loadedAccount = null;
        state = BackupState(videos: state.videos, wifiOnly: state.wifiOnly);
      }
    });
    Future.microtask(_init);
    return const BackupState();
  }

  Future<SharedPreferences> get _p async => _prefs ??= await SharedPreferences.getInstance();

  ApiClient? get _api {
    final s = ref.read(authProvider);
    return s.status == AuthStatus.signedIn ? s.api : null;
  }

  String? get _account {
    final s = ref.read(authProvider);
    return s.user == null ? null : '${s.server}|${s.user!.id}';
  }

  String? _loadedAccount;

  /// Loads the sync setting of the account now signed in (off unless it was turned on for this
  /// very server and account). Uploads queued for another account are dropped.
  Future<void> _switchAccount() async {
    final account = _account;
    if (!_ready || account == _loadedAccount) {
      start();
      return;
    }
    // On first load the tasks restored by _init belong to this account (same server and
    // token); they keep going instead of being copied and sent again from the start.
    if (_loadedAccount != null) {
      await _flushDone();
      await _cancelAll();
    }
    _loadedAccount = account;
    _doneCache = null;
    _assetsStale = true;
    await _loadChunked();
    _log.info('account loaded, ${_chunked.length} big files in pieces');
    final on = account != null && ((await _p).getBool('$_kEnabled:$account') ?? false);
    state = BackupState(
      enabled: on,
      videos: state.videos,
      wifiOnly: state.wifiOnly,
      phase: on ? BackupPhase.scanning : BackupPhase.off,
    );
    start();
  }

  Future<Set<String>> _done() async =>
      _doneCache ??= ((await _p).getStringList('backup.done:$_account') ?? []).toSet();

  Future<void> _saveDone() async {
    _saveTimer ??= Timer(const Duration(seconds: 5), () {
      _saveTimer = null;
      unawaited(_flushDone());
    });
  }

  Future<void> _flushDone() async {
    _saveTimer?.cancel();
    _saveTimer = null;
    final done = _doneCache;
    final account = _account;
    if (done != null && account != null) {
      await (await _p).setStringList('backup.done:$account', done.toList());
    }
  }

  Future<void> _loadChunked() async {
    _chunked.clear();
    final raw = _loadedAccount == null ? null : (await _p).getString('$_kChunked:$_loadedAccount');
    final dir = await _dir();
    for (final j in raw == null ? const [] : jsonDecode(raw) as List) {
      final c = ChunkedUpload.fromJson(j as Map<String, dynamic>);
      if (File('$dir/${c.file}').existsSync()) _chunked[c.asset] = c;
    }
    for (final c in _converted) {
      _chunked[c.asset] = c;
    }
    _converted.clear();
    await _saveChunked();
  }

  Future<void> _saveChunked() async {
    if (_loadedAccount == null) return;
    await (await _p).setString(
      '$_kChunked:$_loadedAccount',
      jsonEncode([for (final c in _chunked.values) c.toJson()]),
    );
  }

  Future<String> _dir() async => '${(await getApplicationSupportDirectory()).path}/$backupDir';

  int get _queuedCount => _queued.length + _chunked.length;

  Future<void> _init() async {
    _night.active; // set up now: iOS may have launched the app for the overnight job
    _fresh.active; // or for a background refresh
    final p = await _p;
    // Older builds kept one switch for the whole app; it must not carry over to other accounts.
    await p.remove(_kEnabled);
    state = state.copyWith(
      videos: p.getBool(_kVideos) ?? true,
      wifiOnly: p.getBool(_kWifiOnly) ?? true,
      deviceName: p.getString(_kDeviceName) ?? '',
    );
    final d = FileDownloader();
    await d.configure(globalConfig: [(Config.resourceTimeout, const Duration(days: 7))]);
    if (Platform.isAndroid) {
      d.configureNotificationForGroup(
        backupGroup,
        running: TaskNotification(t('同步相册'), t('正在上传 {name}', {'name': '{filename}'})),
        progressBar: true,
      );
    }
    _updates = d.updates.listen(_onUpdate);
    // Delivers what finished while the app was suspended or not running.
    await d.start(markDownloadedComplete: false, autoCleanDatabase: true);
    // Uploads still queued from before, for the server signed in now; anything else is dropped.
    // The saved sign-in is read at the same time; until then it isn't known whose the queued
    // uploads are (they used to be dropped here when this ran first).
    await _signInRead();
    final api = _api;
    for (final task in await d.allTasks(group: backupGroup)) {
      final meta = task.metaData;
      final ours =
          api != null &&
          task.url.startsWith('${api.baseUrl}/') &&
          task.headers['Authorization'] == 'Bearer ${api.token}' &&
          meta.isNotEmpty;
      if (!ours) {
        await d.cancelTaskWithId(task.taskId);
      } else if (task.taskId.startsWith(chunkTaskPrefix)) {
        _chunkTasks[task.taskId] = (jsonDecode(meta) as Map)['asset'] as String;
      } else {
        final info = QueuedAsset.fromJson(meta);
        if (info.bytes > chunkBytes && task is UploadTask) {
          await _convert(d, task, info);
        } else {
          _queued[task.taskId] = info;
        }
      }
    }
    await _fixQueuedProtection();
    _ready = true;
    _log.info(
      'ready: ${_queued.length} uploads and ${_chunkTasks.length} pieces in the queue, '
      '${_converted.length} big files to continue in pieces, signed in: ${api != null}',
    );
    await _switchAccount();
  }

  Future<void> _signInRead() async {
    if (ref.read(authProvider).status != AuthStatus.loading) return;
    final done = Completer<void>();
    final sub = ref.listen(authProvider.select((s) => s.status), (_, status) {
      if (status != AuthStatus.loading && !done.isCompleted) done.complete();
    });
    await done.future.timeout(const Duration(seconds: 20), onTimeout: () {});
    sub.close();
  }

  /// Moves a big file queued by an older build as one request over to piece-by-piece upload,
  /// keeping its copy (exporting a big video again takes long).
  Future<void> _convert(FileDownloader d, UploadTask task, QueuedAsset info) async {
    final dir = await _dir();
    final kept = '${task.filename}.big';
    try {
      await File('$dir/${task.filename}').rename('$dir/$kept');
      final taken = int.tryParse(
        utf8.decode(
          base64.decode(_tusField(task.headers['Upload-Metadata'] ?? '', 'lastModified') ?? 'MA=='),
        ),
      );
      _converted.add(
        ChunkedUpload(
          asset: info.asset,
          name: info.name,
          file: kept,
          bytes: info.bytes,
          video: info.video,
          takenMs: taken ?? 0,
        ),
      );
      _log.info('continuing ${info.name} in pieces');
    } on FileSystemException catch (e) {
      _log.info('cannot keep the copy of ${info.name}: $e');
    }
    await d.cancelTaskWithId(task.taskId);
  }

  static String? _tusField(String metadata, String key) {
    for (final kv in metadata.split(',')) {
      final p = kv.trim().split(' ');
      if (p.length == 2 && p[0] == key) return p[1];
    }
    return null;
  }

  Future<void> setEnabled(bool on) async {
    if (on) {
      final perm = await PhotoManager.requestPermissionExtend();
      if (!perm.hasAccess) {
        state = state.copyWith(phase: BackupPhase.noPermission);
        return;
      }
      // Android shows upload progress as a notification (and needs one to keep going).
      if (Platform.isAndroid) await FileDownloader().permissions.request(PermissionType.notifications);
    }
    final account = _account;
    if (account == null) return;
    await (await _p).setBool('$_kEnabled:$account', on);
    state = state.copyWith(
      enabled: on,
      phase: on ? state.phase : BackupPhase.off,
      clearCurrent: true,
      clearEta: true,
    );
    on ? start() : await _cancelAll();
  }

  Future<void> setVideos(bool on) async {
    await (await _p).setBool(_kVideos, on);
    state = state.copyWith(videos: on);
    _assetsStale = true;
    await restart();
  }

  /// The backup name the user gave this phone (shown in Settings). It only applies to what is uploaded from now on.
  Future<void> setDeviceName(String name) async {
    name = name.trim();
    await (await _p).setString(_kDeviceName, name);
    state = state.copyWith(deviceName: name);
  }

  Future<void> setWifiOnly(bool on) async {
    await (await _p).setBool(_kWifiOnly, on);
    state = state.copyWith(wifiOnly: on);
    await restart();
  }

  /// Stops syncing for now (what the system queue already has may still finish).
  void pause() {
    if (state.paused) return;
    _log.info('paused');
    state = state.copyWith(paused: true, downloading: false);
    _gen++;
    _refilling = false;
    _direct = false;
    for (final c in _downloads.toList()) {
      unawaited(c.cancelRequest());
    }
    _downloads.clear();
    _partial.clear();
    _cont.finish();
  }

  void resume() {
    if (!state.paused) return;
    _log.info('resumed');
    state = state.copyWith(paused: false);
    _alive();
    _askToContinue();
    start();
  }

  /// Opens the system settings to allow photo access after it was denied.
  Future<void> openSettings() => PhotoManager.openSetting();

  /// Requeues everything (after the Wi-Fi or video setting changed, or "sync now").
  /// Big files already partly sent continue from where they are (without videos when those
  /// were turned off).
  Future<void> restart() async {
    await _cancelAll(keepChunked: true);
    if (!state.videos) {
      for (final c in _chunked.values.where((c) => c.video).toList()) {
        await _dropChunked(c);
      }
    }
    start();
  }

  Future<void> _cancelAll({bool keepChunked = false}) async {
    if (!keepChunked) _cont.finish();
    await FileDownloader().cancelAll(group: backupGroup);
    _queued.clear();
    _chunkTasks.clear();
    _deferred.clear();
    if (!keepChunked) {
      final api = _api;
      for (final c in _chunked.values) {
        if (api != null && c.location != null) unawaited(api.deleteUpload(c.location!));
      }
      _chunked.clear();
      await _saveChunked();
    }
    final keep = {for (final c in _chunked.values) c.file};
    try {
      final dir = Directory(await _dir());
      if (await dir.exists()) {
        await for (final f in dir.list()) {
          if (!keep.contains(f.uri.pathSegments.last)) await f.delete(recursive: true);
        }
      }
    } on FileSystemException catch (e) {
      _log.warning('cannot remove queued copies', e);
    }
    for (final c in _chunked.values) {
      c.offset = null;
      c.progress = 0;
    }
    state = state.copyWith(queued: _queuedCount, clearCurrent: true, clearEta: true);
  }

  /// Tops up the upload queue if sync is on.
  void start() {
    if (!_ready || !state.enabled || state.paused || _api == null) return;
    _watch();
    if (_direct) return; // uploading by itself in the background; the queue waits
    if (_refilling) {
      _again = true;
      return;
    }
    unawaited(_loop());
  }

  void _watch() {
    if (_watching) return;
    _watching = true;
    // No library change notifications: iOS sends them nonstop while originals come down from
    // iCloud, and the photo plugin answers each with more queries to the photo library, which
    // slows every other request (downloads included). New photos are found when the app is
    // opened and when the list is read again (every 15 minutes).
    _connectivity = Connectivity().onConnectivityChanged.listen((_) => start());
    _watchdog = Timer.periodic(const Duration(minutes: 1), (_) => _checkStuck());
  }

  /// Runs every minute while the app runs: a loop that made no progress for a long while is
  /// stuck (a call into iOS that never returns, a connection that hangs) and is replaced; sync
  /// that stopped with something left is started again.
  void _checkStuck() {
    // (total 0: the library hasn't been read yet, so nothing is known to be left)
    if (!state.enabled || state.paused || (state.pending <= 0 && state.total > 0) || _api == null) return;
    final quiet = DateTime.now().difference(_lastActivity);
    if ((_refilling || _direct) && quiet > const Duration(minutes: 3)) {
      _restart('sync made no progress for ${quiet.inMinutes} min');
    } else if (!_refilling && !_direct && _queuedCount == 0 && quiet > const Duration(minutes: 2)) {
      _alive();
      start();
    }
  }

  /// Drops the running sync loops, with the iCloud downloads they wait on, and starts again:
  /// what restarting the app used to fix (a download that hangs, a loop left over from before iOS
  /// suspended the app).
  void _restart(String why) {
    _log.warning('$why, starting over');
    _gen++;
    _refilling = false;
    _direct = false;
    for (final c in _downloads.toList()) {
      unawaited(c.cancelRequest());
    }
    _downloads.clear();
    _partial.clear();
    _alive();
    start();
  }

  /// iCloud downloads in progress, so a restart can cancel them.
  final Set<PMCancelToken> _downloads = {};

  /// iOS woke the app for half a minute. If the server can be reached and something is left:
  /// a notification (at most every few hours) to open the app, and uploads until the time is up.
  Future<void> _onRefresh() async {
    final api = _api;
    final prefs = await _p;
    final left = state.total > 0 ? state.pending : (prefs.getInt(_kLeft) ?? 0);
    // Already syncing: nothing to add
    if (_cont.active || _night.active || !_inBackground) {
      _fresh.finish();
      return;
    }
    if (api == null || !state.enabled || left <= 0 || (state.wifiOnly && !await _onWifi())) {
      _fresh.finish();
      return;
    }
    try {
      await api.probe().timeout(const Duration(seconds: 6));
    } on Object {
      _log.info('background refresh: server not reachable');
      _fresh.finish();
      return;
    }
    final last = DateTime.fromMillisecondsSinceEpoch(prefs.getInt(_kNotified) ?? 0);
    if (left >= 20 && DateTime.now().difference(last) > const Duration(hours: 6)) {
      await prefs.setInt(_kNotified, DateTime.now().millisecondsSinceEpoch);
      await _fresh.notify(t('可以继续同步相册了'), t('还有 {n} 项没同步，打开 App 即可继续', {'n': left}));
      _log.info('background refresh: asked to open the app, $left left');
    }
    _maybeDirect();
    // Uploads go on until [RefreshSync.going] turns false; then iOS gets the wake back
    await Future<void>.delayed(const Duration(seconds: 24));
    await _flushDone();
    _fresh.finish();
  }

  /// Tries again in a little while (after the library couldn't be read, say).
  void _retryLater() {
    _retry?.cancel();
    _retry = Timer(const Duration(seconds: 30), start);
  }

  /// [f], given up on after [limit]; slow steps are logged.
  Future<T> _step<T>(String what, Future<T> f, Duration limit) async {
    final started = DateTime.now();
    try {
      return await f.timeout(limit);
    } on TimeoutException {
      _log.warning('$what: no answer after ${limit.inSeconds} s');
      rethrow;
    } finally {
      final took = DateTime.now().difference(started);
      if (took >= const Duration(seconds: 5)) _log.info('$what took ${took.inSeconds} s');
      _alive();
    }
  }

  Future<void> _checkLowPower() async {
    final on = await _cont.lowPower();
    if (on != _lowPower) {
      _lowPower = on;
      _log.info('Low Power Mode ${on ? 'on' : 'off'}');
      state = state.copyWith(lowPower: on);
    }
  }

  Future<void> _loop() async {
    final gen = _gen;
    _refilling = true;
    try {
      do {
        _again = false;
        await _refill(gen);
      } while (_again && state.enabled && gen == _gen);
    } on TimeoutException {
      // Logged by [_step]; tried again shortly
      _retryLater();
    } finally {
      if (gen == _gen) _refilling = false;
    }
    if (gen == _gen) _maybeDirect();
  }

  /// Starts uploading by itself if the app is in the background with a continued task running.
  void _maybeDirect() {
    if (_bgActive &&
        _inBackground &&
        state.enabled &&
        !state.paused &&
        !_direct &&
        !_refilling &&
        _api != null) {
      unawaited(_directLoop());
    }
  }

  /// iOS ended the continued task: hand what is left to the system's background queue.
  void _continuedExpired() => start();

  /// Copies and uploads the photos one by one with the app's own connection, as long as the
  /// app is in the background and iOS keeps the continued task running. Big files still go to
  /// the piece-by-piece queue. Back in the foreground the system queue takes over again.
  Future<void> _directLoop() async {
    final api = _api;
    if (api == null) return;
    if (state.wifiOnly && !await _onWifi()) {
      // Nothing to do until Wi-Fi: end the tasks as done, not stalled ("failed")
      _log.info('background upload waits for Wi-Fi');
      _cont.finish();
      _night.finish(more: true);
      return;
    }
    final gen = _gen;
    _direct = true;
    _alive();
    _log.info('uploading in the background${_night.active ? ' (overnight)' : ''}');
    var failures = 0;
    var idle = false; // a whole pass sent nothing: what is left can't be sent now
    var offline = false; // the server can't be reached (away from home, say)

    bool going() => gen == _gen && _bgActive && _inBackground && state.enabled && _api == api;
    try {
      while (going() && !idle) {
        final before = state.synced;
        failures = 0;
        await _directPass(api, () => going() && failures < 3, (o) {
          failures = o == Outcome.retry ? failures + 1 : 0;
        });
        if (failures >= 3) {
          // Not worth trying more now: ended as done so iOS doesn't count it as failed. Picked
          // up again when the network changes, at the next background refresh or overnight.
          _log.info('server not reachable, background upload stops');
          offline = true;
          break;
        }
        final pieces = going() && await _directPieces(api);
        // Uploads still in the system queue (handed over while the app was open) keep going and
        // report back while the app runs: wait for them instead of ending the task
        if (state.synced == before && !pieces && _queued.isEmpty && _chunkTasks.isEmpty) {
          idle = true;
        } else if (state.synced == before && !pieces) {
          // (without reading the whole library again every few seconds)
          for (var i = 0; i < 12 && going() && state.synced == before; i++) {
            await Future<void>.delayed(const Duration(seconds: 5));
          }
        }
      }
      await PhotoManager.clearFileCache();
    } on PlatformException catch (e) {
      _log.warning('cannot read the photo library', e);
    } on FileSystemException catch (e) {
      _log.warning('cannot copy a photo', e);
    } on TimeoutException {
      // Logged by [_step]
    } finally {
      if (gen == _gen) _direct = false;
      await _flushDone();
    }
    if (gen != _gen) return; // replaced by a new loop
    await _driveChunked();
    await _updatePhase();
    // Nothing more the app can send right now (the rest waits for the network, the server or
    // iCloud): end the task as done instead of letting iOS end it as stalled ("failed").
    if (idle || offline || state.pending == 0) {
      _log.info('background upload finished, ${state.pending} left');
      _cont.finish();
      _night.finish(more: state.pending > 0);
    }
    // Back in the foreground, or the task ended: the system queue takes over.
    if (!_bgActive || !_inBackground) start();
  }

  /// One pass over the phone's library, uploading what isn't on the server yet one by one.
  /// [result] hears each upload's outcome; the pass stops when [going] turns false.
  Future<void> _directPass(ApiClient api, bool Function() going, void Function(Outcome) result) async {
    final all = await _localAssets();
    final done = await _done();
    final skip = {
      for (final q in _queued.values) q.asset,
      ..._chunked.keys,
      ..._deferred,
      ..._unreadable,
      ..._slow,
    };
    // Overnight (charging, no watch on the progress) there is time for videos and big originals
    final overnight = _night.active;
    var failures = 0;
    final todo = all.where((a) => !done.contains(a.id) && !skip.contains(a.id)).toList();
    // A few at a time: while one photo comes down from iCloud another goes up
    await _localFirst(todo, going, (asset) async {
      if (!going()) return false;
      // Videos can take minutes to come down from iCloud and go up, longer than iOS lets a
      // background task go without visible progress: they upload while the app is open, or
      // through the system queue
      if (asset.type == AssetType.video && !overnight) return true;
      var slow = false;
      final p = await _prepare(
        asset,
        limit: overnight ? const Duration(minutes: 10) : const Duration(seconds: 40),
        onTimeout: () => slow = true,
      );
      if (p == null) {
        _partial.remove(asset.id);
        if (slow) {
          _noteIcloud(ok: false);
          _slow.add(asset.id); // later, with more time
        } else {
          _unreadable.add(asset.id); // can't be read now: tried again when the app is opened
          state = state.copyWith(failed: state.failed + 1);
        }
        return true;
      }
      _noteIcloud(ok: true);
      final info = p.info;
      if (info.bytes > chunkBytes) {
        _partial.remove(asset.id);
        if (!await _addChunked(p)) {
          _deferred.add(asset.id);
          await _deleteFile(p.copy);
        }
        return true;
      }
      final r = await api.uploadStream(
        body: _counting(p.copy.openRead(), info.asset, info.name, info.bytes),
        length: info.bytes,
        metadata: tusMetadata({
          'filename': info.name,
          'lastModified': '${asset.createDateTime.millisecondsSinceEpoch}',
          if (state.deviceName.isNotEmpty) 'device': state.deviceName,
        }),
      );
      await _deleteFile(p.copy);
      final o = outcomeOf(r.status, r.headers);
      final why = r.status == 0 ? 'network error' : 'HTTP ${r.status}';
      final signedOut = await _recordOutcome(
        o,
        info,
        duplicate: r.headers['wanmory-duplicate'] == 'true',
        code: r.status,
        why: why,
      );
      if (signedOut) return false;
      result(o);
      if (o == Outcome.retry) {
        // The server or the network is down: wait a little (the caller stops after 3)
        await Future<void>.delayed(Duration(seconds: 5 * ++failures));
      } else {
        failures = 0;
      }
      return true;
    });
  }

  bool get _inBackground => WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed;

  Future<bool> _onWifi() async {
    final c = await Connectivity().checkConnectivity();
    return c.contains(ConnectivityResult.wifi) || c.contains(ConnectivityResult.ethernet);
  }

  Future<void> _refill(int gen) async {
    final api = _api;
    if (api == null || !state.enabled) return;
    _alive();
    unawaited(_checkLowPower());
    // Don't show the permission prompt from the background. Either can hang (a pending iOS
    // prompt, the phone locked right after launch): given up on after a while, tried again.
    final perm = await _step(
      'photo access',
      _inBackground
          ? PhotoManager.getPermissionState(requestOption: const PermissionRequestOption())
          : PhotoManager.requestPermissionExtend(),
      // In front iOS may be waiting for the person to answer its prompt
      _inBackground ? const Duration(seconds: 20) : const Duration(minutes: 5),
    );
    if (!perm.hasAccess) {
      _log.info('no access to the photo library ($perm)');
      state = state.copyWith(phase: BackupPhase.noPermission);
      return;
    }

    if (state.total == 0) state = state.copyWith(phase: BackupPhase.scanning);
    final List<AssetEntity> all;
    try {
      all = await _localAssets();
    } on PlatformException catch (e) {
      _log.warning('cannot read the photo library', e);
      state = state.copyWith(phase: BackupPhase.error, message: '读取手机相册失败');
      _retryLater();
      return;
    }
    final done = await _done();
    final queuedAssets = {for (final q in _queued.values) q.asset, ..._chunked.keys, ..._deferred, ..._slow};
    final todo = all.where((a) => !done.contains(a.id) && !queuedAssets.contains(a.id)).toList()
      // Photos first: a video can take minutes to come down from iCloud
      ..sort((a, b) => (a.type == AssetType.video ? 1 : 0) - (b.type == AssetType.video ? 1 : 0));
    final synced = all.where((a) => done.contains(a.id)).length;
    _photosLeft = todo.where((a) => a.type != AssetType.video).length;
    _videosLeft = todo.length - _photosLeft;
    state = state.copyWith(
      total: all.length,
      synced: synced,
      pending: all.length - synced,
      queued: _queuedCount,
    );
    _log.info('library: ${all.length} items, ${all.length - synced} not synced (${todo.length} to queue)');
    if (todo.isNotEmpty && state.phase == BackupPhase.scanning) {
      state = state.copyWith(phase: BackupPhase.uploading);
    }
    // Before copying the first batch, which can take a minute on a phone syncing for the first time
    _askToContinue();

    final deadline = _inBackground ? DateTime.now().add(_backgroundBudget) : null;
    var queuedBytes = _queued.values.fold<int>(0, (s, q) => s + q.bytes);
    final batch = <UploadTask>[];
    var failed = state.failed;
    // A few at a time: a big original still coming down from iCloud holds up one of them,
    // not the whole queue
    await _localFirst(todo, () => gen == _gen && state.enabled && _api != null, (asset) async {
      if (gen != _gen || !state.enabled || _api == null) return false;
      if (_queued.length + batch.length >= _maxQueued || queuedBytes >= _maxQueuedBytes) return false;
      if (deadline != null && DateTime.now().isAfter(deadline)) return false;
      // In the background with the continued task: the direct loop takes over (it reports
      // progress as it goes; this one only when a whole batch is queued)
      if (_bgActive && _inBackground) return false;
      // Finished or queued since the list was made.
      if (done.contains(asset.id) || _queued.containsKey('backup:${asset.id}')) return true;
      try {
        var slow = false;
        // Not forever: a hung download holds up only this one, and only for a while
        final p = await _prepare(
          asset,
          limit: asset.type == AssetType.video ? const Duration(minutes: 5) : const Duration(seconds: 60),
          onTimeout: () => slow = true,
        );
        // Handed to the system queue from here, which reports when it is done
        _partial.remove(asset.id);
        if (p == null) {
          if (slow) {
            _noteIcloud(ok: false);
            _slow.add(asset.id);
          } else {
            failed++;
          }
          return true;
        }
        _noteIcloud(ok: true);
        final info = p.info;
        if (info.bytes > chunkBytes) {
          if (await _addChunked(p)) {
            _eta.size(bytes: info.bytes, video: info.video);
            info.video ? _videosLeft-- : _photosLeft--;
          } else {
            _deferred.add(asset.id);
            await _deleteFile(p.copy);
          }
          return true;
        }
        final task = backupTask(
          api: api,
          info: info,
          fileName: p.fileName,
          taken: asset.createDateTime,
          wifiOnly: state.wifiOnly,
          device: state.deviceName,
        );
        queuedBytes += info.bytes;
        _eta.size(bytes: info.bytes, video: info.video);
        batch.add(task);
        _queued[task.taskId] = info;
        info.video ? _videosLeft-- : _photosLeft--;
        if (batch.length >= 6) await _enqueue(batch);
        return true;
      } on FileSystemException catch (e) {
        // Usually the phone is out of space: stop adding and let the queue drain.
        _log.warning('cannot copy ${asset.id}', e);
        return false;
      }
    });
    if (gen != _gen) return; // replaced by a new loop
    await _enqueue(batch);
    await PhotoManager.clearFileCache();
    state = state.copyWith(failed: failed, queued: _queuedCount);
    await _driveChunked();
    await _updatePhase();
  }

  Future<void> _enqueue(List<UploadTask> batch) async {
    if (batch.isEmpty) return;
    // Taken out before waiting: the other workers keep adding to [batch] meanwhile
    final tasks = List.of(batch);
    batch.clear();
    await FileDownloader().enqueueAll(tasks);
    state = state.copyWith(queued: _queuedCount, phase: BackupPhase.uploading);
  }

  /// Something is left: asks iOS to let the app keep uploading after the user leaves it (the
  /// progress shows on the lock screen). iOS only accepts this from an app in the foreground, so
  /// it is asked as soon as there is something to sync, and again as the user leaves the app
  /// ([leaving]: the app is already inactive then, but still in front).
  void _askToContinue({bool leaving = false}) {
    if (state.pending > 0 && state.enabled) {
      unawaited(_night.schedule());
      unawaited(_fresh.schedule());
    }
    // Not known yet right after launch: try (iOS refuses it if the app isn't in front)
    final life = WidgetsBinding.instance.lifecycleState;
    final inFront = life == null || life == AppLifecycleState.resumed;
    if (state.pending <= 0 || !state.enabled || state.paused || (!inFront && !leaving)) return;
    if (inFront) unawaited(_fresh.allowNotifications());
    unawaited(
      _cont.start(
        title: t('同步相册'),
        subtitle: t('还有 {n} 项', {'n': state.pending}),
        total: state.total * 100,
        done: state.synced * 100,
      ),
    );
  }

  Future<void> _updatePhase() async {
    if (state.total > 0) unawaited(_p.then((p) => p.setInt(_kLeft, state.pending)));
    if (_queuedCount == 0 && state.pending == 0) {
      state = state.copyWith(phase: BackupPhase.done, clearCurrent: true, clearEta: true);
      _cont.finish();
      _night.finish(more: false);
      return;
    }
    _askToContinue();
    if (_queuedCount > 0 && state.wifiOnly && !await _onWifi()) {
      state = state.copyWith(phase: BackupPhase.waitingWifi);
    } else if (_queuedCount > 0) {
      state = state.copyWith(phase: BackupPhase.uploading);
    }
  }

  /// The phone's photos (and videos when chosen), newest first.
  Future<List<AssetEntity>> _localAssets() async {
    final cached = _assets, at = _assetsAt;
    if (cached != null &&
        at != null &&
        !_assetsStale &&
        DateTime.now().difference(at) < const Duration(minutes: 15)) {
      return cached;
    }
    final list = await _step('reading the library', _readLibrary(), const Duration(minutes: 2));
    _assets = list;
    _assetsAt = DateTime.now();
    _assetsStale = false;
    return list;
  }

  Future<List<AssetEntity>> _readLibrary() async {
    final paths = await PhotoManager.getAssetPathList(
      onlyAll: true,
      type: state.videos ? RequestType.common : RequestType.image,
      filterOption: FilterOptionGroup(
        orders: [const OrderOption(type: OrderOptionType.createDate, asc: false)],
      ),
    );
    if (paths.isEmpty) return [];
    final path = paths.first;
    final count = await path.assetCountAsync;
    final out = <AssetEntity>[];
    for (var start = 0; start < count; start += 500) {
      out.addAll(await path.getAssetListRange(start: start, end: (start + 500).clamp(0, count)));
    }
    return out;
  }

  /// Copies the original into the upload directory; null when the file can't be read (for
  /// example still in iCloud without a connection).
  Future<({File copy, String fileName, QueuedAsset info})?> _prepare(
    AssetEntity asset, {
    void Function(double)? onDownload,
    Duration? limit,
    void Function()? onTimeout,
  }) async {
    final video = asset.type == AssetType.video;
    // Originals only in iCloud are downloaded first. Meanwhile the background task's progress
    // moves: by how far the download is when iOS says so, and otherwise slowly by itself, since a
    // step that doesn't move for a little while looks stalled to iOS, which then ends the task
    final started = DateTime.now();
    var reported = 0.0;
    void step(double f, {bool real = true}) {
      if (f <= reported) return;
      reported = f;
      _setPartial(asset.id, f, real: real);
      // The download is the first half of a file's step: shown as 0–100 % of "getting the original"
      _showProgress(asset.id, asset.title ?? '', f * 2, downloading: true);
      onDownload?.call(f);
    }

    final creep = Timer.periodic(const Duration(seconds: 1), (_) {
      final secs = DateTime.now().difference(started).inMilliseconds / 1000;
      step(min(0.48, 0.25 * (1 - exp(-secs / 8)) + secs * 0.004), real: false);
    });
    final handler = Platform.isIOS ? PMProgressHandler() : null;
    final sub = handler?.stream.listen((p) => step(p.progress * 0.5));
    final cancel = PMCancelToken();
    _downloads.add(cancel);
    File? src;
    try {
      final load = asset.loadFile(isOrigin: true, progressHandler: handler, cancelToken: cancel);
      if (limit == null) {
        src = await load;
      } else {
        src = await load.timeout(
          limit,
          onTimeout: () {
            // Too slow for now (a big original still in iCloud): left for later
            unawaited(cancel.cancelRequest());
            _log.info('getting ${asset.id} from iCloud is taking too long, later');
            onTimeout?.call();
            return null;
          },
        );
      }
    } on PlatformException catch (e) {
      // Cancelled by a restart, or iOS couldn't get it: skipped for now
      _log.info('getting ${asset.id} failed: ${e.message}');
      src = null;
    } finally {
      _downloads.remove(cancel);
      creep.cancel();
      await sub?.cancel();
    }
    final took = DateTime.now().difference(started);
    _alive();
    if (took > const Duration(seconds: 3)) _log.info('getting ${asset.id} took ${took.inSeconds} s');
    if (src == null) return null;
    var name = await asset.titleAsync;
    if (name.isEmpty) name = '${asset.id.replaceAll('/', '_')}${video ? '.mov' : '.jpg'}';
    final dot = name.lastIndexOf('.');
    final ext = dot > 0 ? name.substring(dot) : (video ? '.mov' : '.jpg');
    final safe = asset.id.replaceAll(RegExp(r'[^A-Za-z0-9_-]'), '_');
    final fileName = '$safe$ext';
    final dir = Directory(await _dir());
    await dir.create(recursive: true);
    final copy = File('${dir.path}/$fileName');
    // photo_manager's copy lives in the cache: move it when possible, otherwise copy.
    final inCache =
        src.path.contains('/Caches/') || src.path.contains('/tmp/') || src.path.contains('/cache/');
    if (inCache) {
      try {
        await src.rename(copy.path);
      } on FileSystemException {
        await src.copy(copy.path);
        await src.delete();
      }
    } else {
      await src.copy(copy.path);
    }
    await _readableWhileLocked(dir.path);
    await _readableWhileLocked(copy.path);
    final info = QueuedAsset(asset: asset.id, name: name, bytes: await copy.length(), video: video);
    _taken[asset.id] = asset.createDateTime.millisecondsSinceEpoch;
    return (copy: copy, fileName: fileName, info: info);
  }

  final Map<String, int> _taken = {};

  /// Takes a big file into a piece slot; false when none is free (or it doesn't fit).
  Future<bool> _addChunked(({File copy, String fileName, QueuedAsset info}) p) async {
    final busy = _chunked.values.fold<int>(0, (s, c) => s + c.bytes);
    if (_chunked.length >= _maxChunked || (_chunked.isNotEmpty && busy + p.info.bytes > _maxQueuedBytes)) {
      return false;
    }
    final i = p.info;
    _chunked[i.asset] = ChunkedUpload(
      asset: i.asset,
      name: i.name,
      file: p.fileName,
      bytes: i.bytes,
      video: i.video,
      takenMs: _taken.remove(i.asset) ?? 0,
    );
    await _saveChunked();
    state = state.copyWith(queued: _queuedCount, phase: BackupPhase.uploading);
    return true;
  }

  /// Sends the next piece of each big file that has none in the queue (after a pause when
  /// pieces kept failing).
  Future<void> _driveChunked() async {
    final api = _api;
    if (api == null) return;
    final busy = _chunkTasks.values.toSet();
    final now = DateTime.now();
    for (final c in _chunked.values.toList()) {
      if (busy.contains(c.asset)) continue;
      final wait = Duration(minutes: min(30, 1 << min(c.failures, 5)));
      if (c.failures > 0 && c.failedAt != null && now.difference(c.failedAt!) < wait) continue;
      await _nextPiece(api, c);
    }
  }

  /// Asks the server where [c] stands if unknown, cuts the next piece out of the copy and
  /// queues it.
  Future<void> _nextPiece(ApiClient api, ChunkedUpload c) async {
    if (!state.enabled || !_chunked.containsKey(c.asset)) return;
    if (!await _locate(api, c)) return;
    final offset = c.offset!;
    final length = min(chunkBytes, c.bytes - offset);
    try {
      await _cutPiece(c, offset, length);
      await _readableWhileLocked('${await _dir()}/${chunkFileName(c)}');
      final task = chunkTask(api: api, c: c, offset: offset, length: length, wifiOnly: state.wifiOnly);
      c
        ..pieceBytes = length
        ..progress = 0;
      _chunkTasks[task.taskId] = c.asset;
      await FileDownloader().enqueue(task);
      state = state.copyWith(
        queued: _queuedCount,
        phase: BackupPhase.uploading,
        clearNoRoom: state.noRoomFor == c.name,
      );
    } on FileSystemException catch (e) {
      _pieceFailed(c, '$e');
    }
  }

  /// Makes sure [c] has an upload on the server and knows where it stands. False when it can't
  /// go on now: it failed (tried again later), finished, or the server refused it.
  Future<bool> _locate(ApiClient api, ChunkedUpload c) async {
    try {
      if (c.location == null) {
        c.location = await api.createUpload(
          length: c.bytes,
          metadata: tusMetadata({
            'filename': c.name,
            'lastModified': '${c.takenMs}',
            if (state.deviceName.isNotEmpty) 'device': state.deviceName,
          }),
        );
        c.offset = 0;
        await _saveChunked();
      }
      if (c.offset == null) {
        final st = await api.uploadStatus(c.location!);
        if (st == null) {
          // Expired on the server: start a new upload.
          c.location = null;
          await _saveChunked();
          return await _locate(api, c);
        }
        if (st.assetId != null) {
          await _chunkedDone(c, uploaded: true);
          return false;
        }
        c.offset = st.offset;
      }
      if (c.offset! >= c.bytes) {
        // All data arrived but the server couldn't store it: send it again later.
        c.location = null;
        _pieceFailed(c, 'stored nothing after the last piece');
        return false;
      }
      return true;
    } on ApiException catch (e) {
      if (e.status == 507) state = state.copyWith(noRoomFor: c.name);
      if (e.unauthorized) {
        await ref.read(authProvider.notifier).sessionExpired();
      } else if (e.status == 400 || e.status == 413 || e.status == 415) {
        _log.info('server refused ${c.name} (${e.status})');
        await _chunkedDone(c, uploaded: false);
      } else {
        _pieceFailed(c, e.message);
      }
      return false;
    }
  }

  /// Sends the pieces of big files with the app's own connection while it runs in the
  /// background (pieces queued in the system's background session would wait for the charger).
  /// True when any piece went through.
  Future<bool> _directPieces(ApiClient api) async {
    var sent = false;
    final dir = await _dir();
    for (final c in _chunked.values.toList()) {
      if (_chunkTasks.containsValue(c.asset)) continue; // the system is sending a piece of it
      while (_bgActive && _inBackground && state.enabled && _chunked.containsKey(c.asset)) {
        if (!await _locate(api, c)) break;
        final offset = c.offset!;
        final length = min(chunkBytes, c.bytes - offset);
        c
          ..pieceBytes = length
          ..progress = 0;
        final r = await api.uploadPiece(
          location: c.location!,
          offset: offset,
          length: length,
          body: _counting(
            File('$dir/${c.file}').openRead(offset, offset + length),
            c.asset,
            c.name,
            length,
            before: offset,
            total: c.bytes,
          ),
        );
        final res = chunkResultOf(r.status, r.headers);
        switch (res.outcome) {
          case ChunkOutcome.finished:
            await _chunkedDone(c, uploaded: true);
            sent = true;
          case ChunkOutcome.next:
            _sentBytes += length;
            c
              ..offset = res.offset
              ..progress = 0
              ..failures = 0;
            sent = true;
            _reportProgress();
          case ChunkOutcome.refused:
            _log.info('server refused ${c.name}');
            await _chunkedDone(c, uploaded: false);
          case ChunkOutcome.unauthorized:
            await ref.read(authProvider.notifier).sessionExpired();
            return sent;
          case ChunkOutcome.gone:
            c.location = null;
            _pieceFailed(c, 'upload gone on the server');
            await _saveChunked();
          case ChunkOutcome.retry:
            _pieceFailed(c, r.status == 0 ? 'network error' : 'HTTP ${r.status}');
        }
        if (c.failures > 2) break;
        if (c.failures > 0) await Future<void>.delayed(Duration(seconds: 5 * c.failures));
      }
    }
    return sent;
  }

  /// Tells iOS how far sync is (the progress on the lock screen); big files count by how much
  /// of them is sent, so the progress keeps moving while one uploads.
  /// [extra] is how far the file being handled is (0–1): its download from iCloud and its
  /// upload. iOS ends a background task whose progress stops moving, and one file (an original
  /// fetched from iCloud, a video) can take a while.
  /// How far each file being handled is (0–1), by photo ID: several go at once.
  final Map<String, double> _partial = {};

  /// [real]: from bytes actually moving (the creeping estimate during a download is not, so a
  /// hung download still looks stuck to the watchdog).
  void _setPartial(String asset, double f, {bool real = true}) {
    if (real) _alive();
    _partial[asset] = f;
    _reportProgress();
  }

  void _reportProgress() {
    final inBig = _chunked.values.fold<double>(0, (s, c) => s + c.sent / c.bytes);
    final partial = _partial.values.fold<double>(0, (s, f) => s + f);
    _cont.progress(
      total: state.total * 100,
      done: (state.synced * 100 + inBig * 100 + partial * 100).round(),
      subtitle: t('还有 {n} 项', {'n': state.pending}),
    );
  }

  Future<void> _cutPiece(ChunkedUpload c, int offset, int length) async {
    final dir = await _dir();
    final src = await File('$dir/${c.file}').open();
    final out = await File('$dir/${chunkFileName(c)}').open(mode: FileMode.write);
    try {
      await src.setPosition(offset);
      for (var left = length; left > 0;) {
        final block = await src.read(min(left, 4 << 20));
        if (block.isEmpty) throw FileSystemException('copy is shorter than expected', c.file);
        await out.writeFrom(block);
        left -= block.length;
      }
    } finally {
      await src.close();
      await out.close();
    }
  }

  void _pieceFailed(ChunkedUpload c, String why) {
    c
      ..failures += 1
      ..failedAt = DateTime.now()
      ..offset = null
      ..progress = 0;
    _log.info('piece of ${c.name} failed (${c.failures} in a row): $why');
  }

  /// [c] is finished: stored ([uploaded]) or refused by the server.
  Future<void> _chunkedDone(ChunkedUpload c, {required bool uploaded}) async {
    _shownDone(c.asset);
    (await _done()).add(c.asset);
    await _saveDone();
    state = uploaded
        ? state.copyWith(synced: state.synced + 1, pending: state.pending - 1)
        : state.copyWith(failed: state.failed + 1, pending: state.pending - 1);
    if (uploaded) {
      _sentBytes += c.pieceBytes;
      _log.info('uploaded ${c.name} (in pieces)');
    }
    await _dropChunked(c, deleteOnServer: !uploaded);
    if (state.noRoomFor == c.name) state = state.copyWith(clearNoRoom: true);
    start();
  }

  Future<void> _dropChunked(ChunkedUpload c, {bool deleteOnServer = true}) async {
    _chunked.remove(c.asset);
    _deferred.clear();
    await _saveChunked();
    final api = _api;
    if (deleteOnServer && api != null && c.location != null) unawaited(api.deleteUpload(c.location!));
    final dir = await _dir();
    await _deleteFile(File('$dir/${c.file}'));
    await _deleteFile(File('$dir/${chunkFileName(c)}'));
    state = state.copyWith(queued: _queuedCount);
  }

  static const _files = MethodChannel('wanmory/files');

  /// iOS: keeps [path] readable while the phone is locked, when the system sends it. Copies
  /// exported from the photo library can carry "complete" protection, which makes them
  /// unreadable shortly after locking, and the uploads stall until the phone is unlocked.
  /// Returns the protection the file had when it was a different one.
  Future<String?> _readableWhileLocked(String path, {bool log = true}) async {
    if (!Platform.isIOS) return null;
    try {
      final before = await _files.invokeMethod<String>('readableWhileLocked', path);
      if (before == null || before == 'NSFileProtectionCompleteUntilFirstUserAuthentication') return null;
      if (log) _log.info('${path.split('/').last} had file protection $before');
      return before;
    } on PlatformException catch (e) {
      _log.info('cannot change the file protection of $path: ${e.message}');
    } on MissingPluginException {
      // tests
    }
    return null;
  }

  /// Copies queued by earlier builds.
  Future<void> _fixQueuedProtection() async {
    final dir = Directory(await _dir());
    if (!Platform.isIOS || !await dir.exists()) return;
    await _readableWhileLocked(dir.path);
    final changed = <String, int>{};
    await for (final f in dir.list()) {
      final before = await _readableWhileLocked(f.path, log: false);
      if (before != null) changed[before] = (changed[before] ?? 0) + 1;
    }
    if (changed.isNotEmpty) _log.info('made queued copies readable while locked: $changed');
  }

  Future<void> _deleteFile(File f) async {
    try {
      if (await f.exists()) await f.delete();
    } on FileSystemException catch (e) {
      _log.info('cannot delete ${f.path}: $e');
    }
  }

  int get _queuedBytesLeft =>
      _queued.values.fold<int>(0, (s, q) => s + (q.bytes * (1 - q.progress)).round()) +
      _chunked.values.fold<int>(0, (s, c) => s + c.bytes - c.sent);

  int get _inFlight =>
      _queued.values.fold<int>(0, (s, q) => s + (q.bytes * q.progress).round()) +
      _chunked.values.fold<int>(0, (s, c) => s + (c.pieceBytes * c.progress).round());

  // What the settings show as "uploading <name>" with the thin bar under it. Several files
  // upload at once; showing whichever reported last made the name and the bar flicker between
  // them. One file is followed until it finishes (or goes quiet), and the screen is updated a
  // few times a second at most.
  String? _shownKey;
  DateTime _shownAt = DateTime(0);
  DateTime _emittedAt = DateTime(0);

  void _showProgress(String key, String name, double fraction, {bool downloading = false}) {
    final now = DateTime.now();
    if (key != _shownKey) {
      final busy = _shownKey != null && now.difference(_shownAt) < const Duration(milliseconds: 1500);
      if (busy) return;
      _shownKey = key;
    } else if (now.difference(_emittedAt) < const Duration(milliseconds: 250) && fraction < 1) {
      _shownAt = now;
      return;
    }
    _shownAt = now;
    _emittedAt = now;
    state = state.copyWith(
      phase: BackupPhase.uploading,
      current: name,
      currentProgress: fraction.clamp(0, 1),
      downloading: downloading,
      eta: _eta.estimate(queuedBytesLeft: _queuedBytesLeft, photosLeft: _photosLeft, videosLeft: _videosLeft),
    );
  }

  /// The followed file finished: the next progress report may show another one at once.
  void _shownDone(String key) {
    if (_shownKey == key) _shownKey = null;
  }

  /// Reports how much of a file the app sends itself has gone out (for the thin bar).
  Stream<List<int>> _counting(
    Stream<List<int>> body,
    String key,
    String name,
    int length, {
    int before = 0,
    int? total,
  }) {
    var sent = 0;
    return body.map((chunk) {
      sent += chunk.length;
      final f = (before + sent) / (total ?? length);
      _showProgress(key, name, f);
      // Big files count in [_reportProgress] already; small ones move the second half of their step
      if (total == null) _setPartial(key, 0.5 + f * 0.5);
      return chunk;
    });
  }

  void _onUpdate(TaskUpdate update) {
    if (update.task.group != backupGroup) return;
    switch (update) {
      case TaskProgressUpdate(:final progress):
        if (progress < 0) return;
        _alive();
        final String name;
        final double fraction;
        final c = _chunked[_chunkTasks[update.task.taskId]];
        final q = _queued[update.task.taskId];
        final String key;
        if (c != null) {
          c.progress = progress.clamp(0, 1);
          (name, fraction, key) = (c.name, c.sent / c.bytes, c.asset);
        } else if (q != null) {
          q.progress = progress.clamp(0, 1);
          (name, fraction, key) = (q.name, q.progress, q.asset);
        } else {
          return;
        }
        _eta.sample(_sentBytes + _inFlight, DateTime.now());
        _showProgress(key, name, fraction);
      case TaskStatusUpdate(:final status):
        if (!status.isFinalState) return;
        unawaited(_finished(update));
    }
  }

  /// A piece of a big file finished: queue the next one right away (also when woken in the
  /// background), or find out from the server where to go on.
  Future<void> _finishedPiece(TaskStatusUpdate u) async {
    final id = u.task.taskId;
    final asset = _chunkTasks.remove(id) ?? (jsonDecode(u.task.metaData) as Map)['asset'] as String?;
    await _deleteCopy(u.task);
    await FileDownloader().database.deleteRecordsWithIds([id]);
    final c = _chunked[asset];
    final api = _api;
    if (c == null || api == null || u.status == TaskStatus.canceled) return;
    final r = chunkOutcome(u);
    switch (r.outcome) {
      case ChunkOutcome.finished:
        await _chunkedDone(c, uploaded: true);
      case ChunkOutcome.next:
        _sentBytes += c.pieceBytes;
        c
          ..offset = r.offset
          ..progress = 0
          ..failures = 0;
        _reportProgress();
        // In the background with the continued task the app sends the next piece itself (a piece
        // queued now would wait for the charger); otherwise the system queue takes it
        if (_bgActive && _inBackground) {
          _maybeDirect();
        } else {
          await _nextPiece(api, c);
        }
      case ChunkOutcome.refused:
        _log.info('server refused ${c.name}');
        await _chunkedDone(c, uploaded: false);
      case ChunkOutcome.unauthorized:
        await ref.read(authProvider.notifier).sessionExpired();
      case ChunkOutcome.gone:
        c.location = null;
        _pieceFailed(c, 'upload gone on the server');
        await _saveChunked();
        if (c.failures <= 2) await _nextPiece(api, c);
      case ChunkOutcome.retry:
        _pieceFailed(c, '${u.responseStatusCode ?? u.exception?.description}');
        // Resume at once while the app is awake; after repeated failures wait (see _driveChunked).
        if (c.failures <= 2) await _nextPiece(api, c);
    }
    state = state.copyWith(queued: _queuedCount);
  }

  Future<void> _finished(TaskStatusUpdate u) async {
    final id = u.task.taskId;
    if (id.startsWith(chunkTaskPrefix)) return _finishedPiece(u);
    final q = _queued[id] ?? (u.task.metaData.isEmpty ? null : QueuedAsset.fromJson(u.task.metaData));
    // The task stays in _queued until it is marked done, so a refill running meanwhile
    // can't queue the same photo again.
    var signedOut = false;
    try {
      if (q != null && u.status != TaskStatus.canceled) signedOut = await _record(u, q);
    } finally {
      _queued.remove(id);
      state = state.copyWith(queued: _queuedCount);
      await _deleteCopy(u.task);
      await FileDownloader().database.deleteRecordsWithIds([id]);
    }
    if (signedOut || q == null || u.status == TaskStatus.canceled) return;
    // Keep the queue topped up, also when woken in the background.
    start();
    if (_queuedCount == 0 && !_refilling) await _updatePhase();
  }

  /// Records a finished upload; true when the server signed us out.
  Future<bool> _record(TaskStatusUpdate u, QueuedAsset q) {
    final e = u.exception;
    return _recordOutcome(
      outcome(u),
      q,
      duplicate: u.responseHeaders?['wanmory-duplicate'] == 'true',
      code: e is TaskHttpException ? e.httpResponseCode : u.responseStatusCode,
      why: e?.description,
    );
  }

  Future<bool> _recordOutcome(
    Outcome o,
    QueuedAsset q, {
    bool duplicate = false,
    int? code,
    String? why,
  }) async {
    _alive();
    _shownDone(q.asset);
    _partial.remove(q.asset);
    try {
      return await _applyOutcome(o, q, duplicate: duplicate, code: code, why: why);
    } finally {
      _reportProgress();
    }
  }

  Future<bool> _applyOutcome(
    Outcome o,
    QueuedAsset q, {
    required bool duplicate,
    int? code,
    String? why,
  }) async {
    switch (o) {
      case Outcome.uploaded:
        _sentBytes += q.bytes;
        if (state.noRoomFor != null && !_chunked.values.any((c) => c.name == state.noRoomFor)) {
          state = state.copyWith(clearNoRoom: true);
        }
        (await _done()).add(q.asset);
        await _saveDone();
        state = state.copyWith(synced: state.synced + 1, pending: state.pending - 1);
        _log.info('uploaded ${duplicate ? '(already on the server) ' : ''}${q.name}');
      case Outcome.refused:
        _log.info('server refused ${q.name} (${code ?? why})');
        (await _done()).add(q.asset);
        await _saveDone();
        state = state.copyWith(failed: state.failed + 1, pending: state.pending - 1);
      case Outcome.unauthorized:
        await ref.read(authProvider.notifier).sessionExpired();
        return true;
      case Outcome.retry:
        // The system already retried; queue it again on the next pass.
        _log.info('upload of ${q.name} failed: ${code ?? why}');
        state = state.copyWith(message: why, noRoomFor: code == 507 ? q.name : null);
    }
    return false;
  }

  Future<void> _deleteCopy(Task task) async {
    try {
      final f = File(await task.filePath());
      if (await f.exists()) await f.delete();
    } on Object catch (e) {
      _log.info('cannot delete the copy of ${task.taskId}: $e');
    }
  }
}
