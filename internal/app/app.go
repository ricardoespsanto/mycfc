package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	csrf "filippo.io/csrf/gorilla"
	"github.com/alexedwards/scs/v2"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	legalcontent "github.com/cfcoimbra/mycfc/docs/legal"
	"github.com/cfcoimbra/mycfc/internal/activity"
	"github.com/cfcoimbra/mycfc/internal/activity/polar"
	"github.com/cfcoimbra/mycfc/internal/config"
	"github.com/cfcoimbra/mycfc/internal/db"
	"github.com/cfcoimbra/mycfc/internal/db/generated"
	"github.com/cfcoimbra/mycfc/internal/emailverification"
	"github.com/cfcoimbra/mycfc/internal/guardianauthority"
	"github.com/cfcoimbra/mycfc/internal/handlers"
	"github.com/cfcoimbra/mycfc/internal/httpx"
	"github.com/cfcoimbra/mycfc/internal/mediauploads"
	"github.com/cfcoimbra/mycfc/internal/passwordreset"
	"github.com/cfcoimbra/mycfc/internal/release"
	"github.com/cfcoimbra/mycfc/internal/sessionstore"
	"github.com/cfcoimbra/mycfc/internal/storage"
	"github.com/cfcoimbra/mycfc/internal/trainingcompat"
	"github.com/cfcoimbra/mycfc/ui/components"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Application struct {
	Config                  config.Config
	Logger                  *slog.Logger
	Location                *time.Location
	Pool                    *pgxpool.Pool
	Sessions                *scs.SessionManager
	SessionStore            *sessionstore.PostgresStore
	ObjectStore             storage.ObjectStore
	EmailWorker             *emailverification.Worker
	GuardianAuthorityWorker *guardianauthority.Worker
	Server                  *http.Server
}

var (
	loadApplicationConfig = config.Load
	openApplicationPool   = pgxpool.NewWithConfig
	pingApplicationPool   = func(ctx context.Context, pool *pgxpool.Pool) error {
		if err := pool.Ping(ctx); err != nil {
			return err
		}
		if err := db.VerifyDatedParticipationRuntime(ctx, pool); err != nil {
			return err
		}
		_, err := db.VerifyTrainingRhythmRuntime(ctx, pool, db.TrainingScheduleCapabilities{ReaderVersion: trainingcompat.ReaderGeneration, WriterVersion: trainingcompat.WriterGeneration})
		return err
	}
	loadApplicationAWS = awsconfig.LoadDefaultConfig
)

func New(ctx context.Context) (*Application, error) {
	cfg, err := loadApplicationConfig(ctx)
	if err != nil {
		return nil, err
	}

	logger := newLogger(cfg, os.Stdout)
	slog.SetDefault(logger)

	location, err := time.LoadLocation("Europe/Lisbon")
	if err != nil {
		return nil, fmt.Errorf("load Europe/Lisbon: %w", err)
	}

	databaseURL, err := cfg.ResolvedDatabaseURL()
	if err != nil {
		return nil, err
	}
	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, errors.New("parse DATABASE_URL")
	}
	poolConfig.MaxConns = cfg.DBMaxConns
	poolConfig.MinConns = cfg.DBMinConns
	poolConfig.MaxConnLifetime = cfg.DBMaxConnLifetime
	poolConfig.MaxConnIdleTime = cfg.DBMaxConnIdleTime
	poolConfig.HealthCheckPeriod = cfg.DBHealthCheckPeriod

	pool, err := openApplicationPool(ctx, poolConfig)
	if err != nil {
		return nil, errors.New("open database pool")
	}
	pingContext, cancelPing := context.WithTimeout(ctx, 5*time.Second)
	defer cancelPing()
	if err := pingApplicationPool(pingContext, pool); err != nil {
		pool.Close()
		return nil, errors.New("database readiness or dated participation contract failed")
	}

	runtimeReadiness := newTrainingReadiness(pool, cfg)
	if runtimeReadiness.requireAdmission {
		if err = runtimeReadiness.Ping(pingContext); err != nil {
			pool.Close()
			return nil, errors.New("training schedule external admission failed")
		}
	}

	sessions := scs.New()
	sessionStore := sessionstore.New(pool, sessions.Codec)
	sessions.Store = sessionStore
	sessions.Lifetime = cfg.SessionLifetime
	sessions.IdleTimeout = cfg.SessionIdleTimeout
	sessions.Cookie.Name = "mycfc_session"
	sessions.Cookie.HttpOnly = true
	sessions.Cookie.Path = "/"
	sessions.Cookie.SameSite = http.SameSiteLaxMode
	sessions.Cookie.Secure = cfg.IsProduction()
	sessions.Cookie.Domain = cfg.CookieDomain

	awsCfg, err := loadApplicationAWS(ctx, awsconfig.WithRegion(cfg.AWSRegion))
	if err != nil {
		sessionStore.StopCleanup()
		pool.Close()
		return nil, fmt.Errorf("load AWS configuration: %w", err)
	}
	s3Client := s3.NewFromConfig(awsCfg, func(options *s3.Options) {
		options.UsePathStyle = cfg.S3ForcePathStyle
		if cfg.S3Endpoint != "" {
			options.BaseEndpoint = aws.String(cfg.S3Endpoint)
		}
	})
	objectStore := storage.NewS3Store(s3Client, cfg.S3BucketName)
	var uploadCoordinator *mediauploads.UploadCoordinator
	uploadPublicKey, uploadDigestKey, uploadConfigured, err := cfg.MediaUploadKeys()
	if err != nil {
		sessionStore.StopCleanup()
		pool.Close()
		return nil, err
	}
	if uploadConfigured {
		protector, protectorErr := mediauploads.NewX25519UploadIntentProtector(cfg.MediaUploadEncryptionKeyID, uploadPublicKey, cfg.MediaUploadDigestKeyID, uploadDigestKey)
		if protectorErr != nil {
			sessionStore.StopCleanup()
			pool.Close()
			return nil, fmt.Errorf("configure privacy upload protection: %w", protectorErr)
		}
		uploadCoordinator = &mediauploads.UploadCoordinator{Store: mediauploads.PostgresUploadIntentStore{Queries: dbgen.New(pool)}, Objects: objectStore, Protector: protector}
	}
	csrfKey, err := cfg.CSRFAuthKey()
	if err != nil {
		sessionStore.StopCleanup()
		pool.Close()
		return nil, err
	}
	verificationKey, err := cfg.EmailVerificationHMACKey()
	if err != nil {
		sessionStore.StopCleanup()
		pool.Close()
		return nil, err
	}
	smtpSender, err := emailverification.NewSMTPSender(emailverification.SMTPConfig{
		Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername,
		Password: cfg.SMTPPassword.Value(), FromAddress: cfg.SMTPFromAddress,
		FromName: cfg.SMTPFromName, TLSMode: cfg.SMTPTLSMode, Timeout: cfg.SMTPTimeout,
	})
	if err != nil {
		sessionStore.StopCleanup()
		pool.Close()
		return nil, fmt.Errorf("configure SMTP client: %w", err)
	}

	assets, err := loadAssetManifest()
	if err != nil {
		sessionStore.StopCleanup()
		pool.Close()
		return nil, err
	}
	legalMeta := components.PageMeta{PrivacyNoticeURL: cfg.PrivacyNoticeURL, CookieNoticeURL: cfg.CookieNoticeURL, DataRightsContact: cfg.DataRightsContact}
	landing := handlers.Landing{
		PageMeta: components.PageMeta{Title: "Clube Fluvial de Coimbra | MyCFCoimbra", StylesheetURL: assets["app.css"], ScriptURL: assets["app.js"], BrandImageURL: assets["images/cfc-logo.png"], PrivacyNoticeURL: legalMeta.PrivacyNoticeURL, CookieNoticeURL: legalMeta.CookieNoticeURL, DataRightsContact: legalMeta.DataRightsContact},
		HeroURL:  assets["images/cfc-hero.png"],
	}
	legalDocuments := legalcontent.Documents()
	termsDocument := legalDocuments["termos-gerais"]
	imageDocument := legalDocuments["uso-imagem"]
	minorDocument := legalDocuments["responsabilidade-menor"]
	privacyDocument := legalDocuments["privacidade"]
	versionedLegalURL := func(document legalcontent.Document) string { return "/legal/" + document.Slug + "/" + document.Version }
	login := handlers.Login{
		Users:    dbgen.New(pool),
		Sessions: sessions,
		PageMeta: components.PageMeta{
			StylesheetURL:    assets["app.css"],
			ScriptURL:        assets["app.js"],
			BrandImageURL:    assets["images/cfc-logo.png"],
			PrivacyNoticeURL: legalMeta.PrivacyNoticeURL, CookieNoticeURL: legalMeta.CookieNoticeURL, DataRightsContact: legalMeta.DataRightsContact,
		},
	}
	registration := handlers.Registration{
		Store: handlers.PostgresRegistrationStore{Pool: pool}, Sessions: sessions, Location: location,
		TermsVersion: termsDocument.Version, TermsSHA256: termsDocument.SHA256,
		ImageVersion: imageDocument.Version, ImageSHA256: imageDocument.SHA256,
		TermsURL: versionedLegalURL(termsDocument), ImageURL: versionedLegalURL(imageDocument),
		AntiBotKey: csrfKey,
		PageMeta:   components.PageMeta{StylesheetURL: assets["app.css"], ScriptURL: assets["app.js"], BrandImageURL: assets["images/cfc-logo.png"], PrivacyNoticeURL: legalMeta.PrivacyNoticeURL, CookieNoticeURL: legalMeta.CookieNoticeURL, DataRightsContact: legalMeta.DataRightsContact},
	}
	if cfg.TurnstileSiteKey != "" {
		registration.TurnstileSiteKey = cfg.TurnstileSiteKey
		registration.TurnstileVerifier = handlers.CloudflareTurnstileVerifier{Secret: cfg.TurnstileSecretKey.Value(), Client: &http.Client{Timeout: 5 * time.Second}}
	}
	pageMeta := components.PageMeta{
		StylesheetURL:    assets["app.css"],
		ScriptURL:        assets["app.js"],
		BrandImageURL:    assets["images/cfc-logo.png"],
		PrivacyNoticeURL: legalMeta.PrivacyNoticeURL, CookieNoticeURL: legalMeta.CookieNoticeURL, DataRightsContact: legalMeta.DataRightsContact,
	}
	system := handlers.System{PageMeta: pageMeta}
	verificationService := emailverification.Service{Store: dbgen.New(pool), BaseURL: cfg.BaseURL, Key: verificationKey}
	passwordResetService := passwordreset.Service{Store: dbgen.New(pool), BaseURL: cfg.BaseURL, Key: verificationKey}
	emailVerification := handlers.EmailVerification{Service: verificationService, Sessions: sessions, PageMeta: pageMeta, System: system}
	passwordRecovery := handlers.PasswordRecovery{Service: passwordResetService, Sessions: sessions, PageMeta: pageMeta, System: system, Limiter: handlers.NewPasswordRecoveryLimiter(), Logger: logger}
	emailWorker := &emailverification.Worker{Store: dbgen.New(pool), Sender: smtpSender, Service: verificationService, PasswordReset: passwordResetService, GuardianKey: verificationKey, Logger: logger}
	guardianAuthorityWorker := &guardianauthority.Worker{Store: dbgen.New(pool), Logger: logger, Key: verificationKey, BaseURL: cfg.BaseURL}
	var appReleasedAt time.Time
	if cfg.AppReleasedAt != "" {
		appReleasedAt, _ = time.Parse(time.RFC3339, cfg.AppReleasedAt)
	}
	releaseChecker := release.NewChecker(&http.Client{Timeout: cfg.ReleaseCheckTimeout}, cfg.ReleaseRepository, cfg.AppVersion, cfg.GITSHA, appReleasedAt, cfg.ReleaseCheckCacheTTL, time.Now)
	guardianAuthority := handlers.PostgresGuardianAuthorityStore{DB: pool}
	guardianAuthFreshness := time.Hour
	if cfg.AppEnv == "test" {
		// Browser tests exercise the stale-authentication branch without waiting
		// an hour. Production and local application behavior remains exactly 60m.
		guardianAuthFreshness = time.Nanosecond
	}
	dashboard := handlers.Dashboard{
		Store:                 dbgen.New(pool),
		Fleet:                 dbgen.New(pool),
		Equipment:             dbgen.New(pool),
		Releases:              releaseChecker,
		Features:              dbgen.New(pool),
		Objects:               objectStore,
		Uploads:               uploadCoordinator,
		MaxRequestBytes:       cfg.MaxRequestBytes,
		MaxPhotoBytes:         cfg.MaxPhotoBytes,
		Dependents:            handlers.PostgresGuardianDependentStore{Pool: pool, Key: verificationKey},
		GuardianAuthority:     guardianAuthority,
		GuardianHandoffs:      handlers.PostgresGuardianAgeHandoffStore{DB: pool},
		PageMeta:              pageMeta,
		System:                system,
		Logger:                logger,
		Location:              location,
		Sessions:              sessions,
		ResponsibilityVersion: minorDocument.Version, ResponsibilitySHA256: minorDocument.SHA256,
		ResponsibilityURL:      versionedLegalURL(minorDocument),
		GuardianInvitationKey:  verificationKey,
		GuardianHandoffKey:     verificationKey,
		GuardianHandoffBaseURL: cfg.BaseURL,
		GuardianAuthFreshness:  guardianAuthFreshness,
		GuardianInfographicURL: assets["images/guardian-access-infographic-pt.png"],
	}
	auth := handlers.Auth{Users: dbgen.New(pool), Features: dbgen.New(pool), GuardianAuthority: dbgen.New(pool), Sessions: sessions, System: system}
	repair := handlers.Repair{Store: dbgen.New(pool), Objects: objectStore, Uploads: uploadCoordinator, Sessions: sessions, MaxRequestBytes: cfg.MaxRequestBytes, MaxPhotoBytes: cfg.MaxPhotoBytes, Location: location, PageMeta: pageMeta, System: system}
	events := handlers.Events{Store: dbgen.New(pool), DB: pool, PageMeta: pageMeta, Location: location, Sessions: sessions, System: system}
	announcements := handlers.Announcements{Store: dbgen.New(pool), DB: pool, PageMeta: pageMeta, Location: location, Sessions: sessions, System: system}
	training := handlers.Training{Store: handlers.PostgresTrainingScheduleStore{Querier: dbgen.New(pool), Pool: pool}, PageMeta: pageMeta, Location: location, Sessions: sessions, System: system}
	structuredTraining := handlers.StructuredTraining{HTTPWriteTimeout: cfg.HTTPWriteTimeout, Announcements: handlers.PostgresCoachAnnouncementStore{Pool: pool}, Attendance: handlers.PostgresTrainingAttendanceStore{Pool: pool}, AttendancePeriod: handlers.PostgresTrainingAttendancePeriodStore{Pool: pool}, SelfReports: handlers.PostgresTrainingSelfReportStore{Pool: pool}, Notes: handlers.PostgresCoachNoteStore{Pool: pool}, Setup: handlers.PostgresTrainingSetupStore{Pool: pool}, Groups: handlers.PostgresTrainingGroupStore{Pool: pool}, Store: handlers.PostgresStructuredTrainingStore{Pool: pool}, PageMeta: pageMeta, Location: location, Sessions: sessions, System: system}
	dashboard.CoachPlanning = &structuredTraining
	structuredTraining.Placements = &handlers.TrainingPlacements{Store: handlers.PostgresTrainingPlacementStore{Pool: pool}, PageMeta: pageMeta, System: system, Sessions: sessions, HTTPWriteTimeout: cfg.HTTPWriteTimeout}
	structuredTraining.Workouts = &handlers.StructuredWorkout{Store: handlers.PostgresFocusedWorkoutStore{Pool: pool}, PageMeta: pageMeta, System: system, HTTPWriteTimeout: cfg.HTTPWriteTimeout}
	structuredTraining.Reuse = &handlers.StructuredReuse{Store: handlers.PostgresStructuredReuseStore{Pool: pool}, Groups: handlers.PostgresTrainingGroupStore{Pool: pool}, PageMeta: pageMeta, System: system, HTTPWriteTimeout: cfg.HTTPWriteTimeout}
	members := handlers.Members{Seasons: handlers.Seasons{Store: handlers.PostgresSeasonStore{Pool: pool}, System: system, PageMeta: pageMeta, Sessions: sessions}, Store: dbgen.New(pool), PageMeta: pageMeta, Location: location, Sessions: sessions, System: system, Classification: handlers.Classification{Setup: handlers.PostgresTrainingSetupStore{Pool: pool}, Store: handlers.PostgresClassificationStore{Pool: pool}, Definitions: handlers.PostgresDefinitionStore{Pool: pool}}, Definitions: handlers.Definitions{Setup: handlers.PostgresTrainingSetupStore{Pool: pool}, Store: handlers.PostgresDefinitionStore{Pool: pool}}}
	profile := handlers.Profile{Store: handlers.PostgresProfileStore{Pool: pool}, Objects: objectStore, Uploads: uploadCoordinator, PageMeta: pageMeta, Location: location, Sessions: sessions, System: system, MaxRequestBytes: cfg.MaxRequestBytes, MaxPhotoBytes: cfg.MaxPhotoBytes, ImageVersion: imageDocument.Version, ImageSHA256: imageDocument.SHA256, ImageURL: versionedLegalURL(imageDocument), HealthVersion: privacyDocument.Version, HealthSHA256: privacyDocument.SHA256, HealthURL: versionedLegalURL(privacyDocument), HealthConsentStatement: legalcontent.HealthConsentStatement}
	polarKey, polarKeyID, polarEnabled, polarConfigErr := cfg.PolarCredentials()
	if polarConfigErr != nil {
		sessionStore.StopCleanup()
		pool.Close()
		return nil, polarConfigErr
	}
	polarClient := polar.Client{}
	var polarVault activity.CredentialVault
	if polarEnabled {
		polarClient = polar.Client{ClientID: cfg.PolarClientID, ClientSecret: cfg.PolarClientSecret.Value(), RedirectURL: strings.TrimRight(cfg.BaseURL, "/") + "/oauth/polar/callback"}
		polarVault, _ = activity.NewAESGCMVault(polarKey, polarKeyID)
	}
	polarIntegration := handlers.PolarIntegration{Store: dbgen.New(pool), Vault: polarVault, Client: polarClient, Sessions: sessions, System: system, PageMeta: pageMeta}
	login.ActivitySync = polarIntegration
	news := handlers.News{Store: dbgen.New(pool), PageMeta: pageMeta, Location: location, Sessions: sessions, System: system}
	suggestions := handlers.Suggestions{Store: dbgen.New(pool), PageMeta: pageMeta, Location: location, Sessions: sessions, System: system}
	photoAlbums := handlers.PhotoAlbums{Store: dbgen.New(pool), DB: pool, PageMeta: pageMeta, Location: location, Sessions: sessions, System: system}
	foundation := handlers.Foundation{PageMeta: pageMeta}
	router := auth.Load(newRouter(runtimeReadiness, sessions, landing, login, registration, emailVerification, passwordRecovery, auth, dashboard, repair, events, announcements, training, structuredTraining, members, profile, news, suggestions, photoAlbums, foundation, polarIntegration))
	csrfMiddleware := csrfProtection(csrfKey, system)

	trusted, err := cfg.TrustedProxyCIDRs()
	if err != nil {
		sessionStore.StopCleanup()
		pool.Close()
		return nil, err
	}

	server := newHTTPServer(cfg, logger, sessions, system, csrfMiddleware, trusted, router, runtimeReadiness)

	return &Application{
		Config:                  cfg,
		Logger:                  logger,
		Location:                location,
		Pool:                    pool,
		Sessions:                sessions,
		SessionStore:            sessionStore,
		ObjectStore:             objectStore,
		EmailWorker:             emailWorker,
		GuardianAuthorityWorker: guardianAuthorityWorker,
		Server:                  server,
	}, nil
}

func newHTTPServer(cfg config.Config, logger *slog.Logger, sessions *scs.SessionManager, system handlers.System, csrfMiddleware func(http.Handler) http.Handler, trusted []netip.Prefix, router http.Handler, admission ...readinessProbe) *http.Server {
	admissionMiddleware := func(next http.Handler) http.Handler { return next }
	if len(admission) > 0 {
		admissionMiddleware = func(next http.Handler) http.Handler { return trainingAdmissionGuard(admission[0], next) }
	}
	handler := httpx.Chain(router, httpx.PublicationIngressMiddleware(cfg.HTTPWriteTimeout), httpx.RecoveryMiddleware(logger, http.HandlerFunc(system.InternalError)), httpx.RequestIDMiddleware(), httpx.TrustedProxyMiddleware(trusted), httpx.SecurityHeadersMiddleware(cfg.IsProduction(), cfg.ObjectStorageOrigin()), httpx.AccessLogMiddleware(logger), admissionMiddleware, func(next http.Handler) http.Handler { return sessions.LoadAndSave(next) }, func(next http.Handler) http.Handler { return csrfMiddleware(next) })
	return &http.Server{Addr: cfg.HTTPAddress(), Handler: handler, ReadHeaderTimeout: cfg.HTTPReadHeaderTimeout, ReadTimeout: cfg.HTTPReadTimeout, WriteTimeout: cfg.HTTPWriteTimeout, IdleTimeout: cfg.HTTPIdleTimeout}
}

func csrfProtection(authKey []byte, system handlers.System) func(http.Handler) http.Handler {
	return csrf.Protect(authKey, csrf.ErrorHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		system.RequestRejected(w, r)
	})))
}

func (a *Application) Close() {
	if a.SessionStore != nil {
		a.SessionStore.StopCleanup()
	}
	if a.Pool != nil {
		a.Pool.Close()
	}
}

func (a *Application) Run(ctx context.Context) error {
	serverErrors := make(chan error, 1)
	go func() {
		a.Logger.Info("server starting", "address", a.Server.Addr, "version", a.Config.AppVersion)
		err := a.Server.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
			return
		}
		serverErrors <- nil
	}()

	signalContext, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if a.EmailWorker != nil {
		go a.EmailWorker.Run(signalContext)
	}
	if a.GuardianAuthorityWorker != nil {
		go a.GuardianAuthorityWorker.Run(signalContext)
	}

	select {
	case err := <-serverErrors:
		if err != nil {
			return fmt.Errorf("serve HTTP: %w", err)
		}
		return nil
	case <-signalContext.Done():
		a.Logger.Info("shutdown requested")
	}

	shutdownContext, cancel := context.WithTimeout(context.Background(), a.Config.ShutdownTimeout)
	defer cancel()
	if err := a.Server.Shutdown(shutdownContext); err != nil {
		return fmt.Errorf("shutdown HTTP server: %w", err)
	}
	if err := <-serverErrors; err != nil {
		return fmt.Errorf("serve HTTP during shutdown: %w", err)
	}
	return nil
}
