package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/lib/pq"
	"github.com/shopspring/decimal"
)

type DomainService struct {
	db         *sql.DB
	secrets    SecretEncryptor
	client     *http.Client
	invalidate func(context.Context, int64)
}

func NewDomainService(db *sql.DB, secrets SecretEncryptor, users *UserService) *DomainService {
	return &DomainService{db: db, secrets: secrets, invalidate: users.invalidateBalanceCaches,
		client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type DomainSettings struct {
	Visibility   string          `json:"visibility"`
	UserIDs      []int64         `json:"user_ids"`
	AccountID    string          `json:"account_id"`
	Configured   bool            `json:"configured"`
	Multiplier   decimal.Decimal `json:"multiplier"`
	Fee          decimal.Decimal `json:"fee"`
	USDToCNYRate decimal.Decimal `json:"usd_to_cny_rate"`
	RoundUp      bool            `json:"round_up"`
	Suffixes     []string        `json:"suffixes"`
	encrypted    string
}

func (cfg DomainSettings) Visible(id int64, admin bool) bool {
	return admin || cfg.Visibility == "all" || (cfg.Visibility == "selected" && slices.Contains(cfg.UserIDs, id))
}

func (s *DomainService) Settings(ctx context.Context) (DomainSettings, error) {
	var cfg DomainSettings
	err := s.db.QueryRowContext(ctx, `SELECT visibility,user_ids,account_id,token_encrypted,multiplier,fee,suffixes,usd_to_cny_rate,round_up FROM domain_service_settings WHERE id=1`).
		Scan(&cfg.Visibility, pq.Array(&cfg.UserIDs), &cfg.AccountID, &cfg.encrypted, &cfg.Multiplier, &cfg.Fee, pq.Array(&cfg.Suffixes), &cfg.USDToCNYRate, &cfg.RoundUp)
	cfg.Configured = cfg.AccountID != "" && cfg.encrypted != ""
	return cfg, err
}

var domainAccountID = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

func (s *DomainService) SaveSettings(ctx context.Context, cfg DomainSettings, token string, clear bool) error {
	invalid := infraerrors.BadRequest("DOMAIN_SETTINGS", "请检查可见范围、账号和报价设置")
	cfg.AccountID = strings.TrimSpace(cfg.AccountID)
	token = strings.TrimSpace(token)
	if (cfg.Visibility != "selected" && cfg.Visibility != "all") || (!clear && cfg.AccountID != "" && !domainAccountID.MatchString(cfg.AccountID)) ||
		cfg.Multiplier.Exponent() < -12 || cfg.Multiplier.Exponent() > 8 || cfg.Fee.Exponent() < -12 || cfg.Fee.Exponent() > 8 ||
		!cfg.Multiplier.IsPositive() || cfg.Multiplier.GreaterThan(decimal.NewFromInt(10000)) || !cfg.Multiplier.Equal(cfg.Multiplier.Round(4)) ||
		cfg.Fee.IsNegative() || cfg.Fee.GreaterThan(decimal.NewFromInt(1000000)) || !cfg.Fee.Equal(cfg.Fee.Round(2)) {
		return invalid
	}
	rate := cfg.USDToCNYRate
	if rate.Exponent() < -12 || rate.Exponent() > 8 || rate.IsNegative() || rate.GreaterThan(decimal.NewFromInt(10000)) ||
		!rate.Equal(rate.Round(6)) || (cfg.RoundUp && rate.IsZero()) {
		return infraerrors.BadRequest("DOMAIN_RATE", "请检查人民币汇率，向上取整需要设置正汇率")
	}
	ids := append([]int64{}, cfg.UserIDs...)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) > 0 {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE id=ANY($1) AND deleted_at IS NULL`, pq.Array(ids)).Scan(&n); err != nil {
			return err
		}
		if n != len(ids) {
			return infraerrors.BadRequest("DOMAIN_USERS", "部分用户已不存在，请移除后保存")
		}
	}
	suffixes := []string{}
	for _, raw := range cfg.Suffixes {
		v := domainASCII(strings.TrimPrefix(strings.TrimSpace(raw), "."))
		if v == "" {
			return infraerrors.BadRequest("DOMAIN_SUFFIX_INVALID", "请检查允许的域名后缀")
		}
		if !slices.Contains(suffixes, v) {
			suffixes = append(suffixes, v)
		}
	}
	var encrypted string
	if clear {
		cfg.AccountID = ""
	} else if token != "" {
		if cfg.AccountID == "" || strings.ContainsAny(token, " \r\n\t") {
			return invalid
		}
		var err error
		encrypted, err = s.secrets.Encrypt(token)
		if err != nil {
			return err
		}
	}
	// Leaving the token blank preserves it only for the same account.
	res, err := s.db.ExecContext(ctx, `UPDATE domain_service_settings SET visibility=$1,user_ids=$2,
 account_id=$3,token_encrypted=CASE WHEN $4 OR $5<>'' THEN $5 ELSE token_encrypted END,
 multiplier=$6,fee=$7,suffixes=$8,usd_to_cny_rate=$9,round_up=$10 WHERE id=1 AND ($4 OR $5<>'' OR account_id=$3)`,
		cfg.Visibility, pq.Array(ids), cfg.AccountID, clear, encrypted, cfg.Multiplier, cfg.Fee, pq.Array(suffixes), rate, cfg.RoundUp)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return infraerrors.BadRequest("DOMAIN_TOKEN", "更换账号时请填写对应的 API Token")
	}
	return nil
}

type DomainApplication struct {
	ID           int64           `json:"id"`
	UserID       int64           `json:"user_id"`
	Email        string          `json:"email,omitempty"`
	Domain       string          `json:"domain"`
	Registration string          `json:"registration"`
	Renewal      string          `json:"renewal"`
	USDToCNYRate decimal.Decimal `json:"usd_to_cny_rate"`
	RoundUp      bool            `json:"round_up"`
	Status       string          `json:"status"`
	CreatedAt    time.Time       `json:"created_at"`
	ReviewedAt   *time.Time      `json:"reviewed_at"`
	ReviewedBy   *int64          `json:"reviewed_by,omitempty"`
	Note         string          `json:"note"`
	BalanceAfter *string         `json:"balance_after,omitempty"`
	CanPay       bool            `json:"can_pay"`
}

var errDomainFunds = infraerrors.Conflict("DOMAIN_FUNDS", "余额不足，请充值后再处理")

func (s *DomainService) Apply(ctx context.Context, cfg DomainSettings, userID int64, input DomainQuote) (int64, error) {
	name := domainASCII(input.Name)
	if !cfg.allowed(name) {
		return 0, errDomainSuffix
	}
	quotes, err := s.check(ctx, cfg, []string{name})
	if err != nil {
		return 0, err
	}
	q := quotes[0]
	if !q.Available {
		return 0, infraerrors.Conflict("DOMAIN_TAKEN", "该域名当前不可申请")
	}
	if input.Registration != q.Registration || input.Renewal != q.Renewal ||
		input.USDToCNYRate != q.USDToCNYRate || input.RoundUp != q.RoundUp {
		return 0, infraerrors.Conflict("DOMAIN_REQUOTE", "报价已变化，请重新查询并确认")
	}
	var id int64
	err = s.db.QueryRowContext(ctx, `WITH eligible AS (
 SELECT id FROM users WHERE id=$1 AND deleted_at IS NULL AND balance >= $3::numeric
 ), inserted AS (
 INSERT INTO domain_applications(user_id,domain,registration,renewal,usd_to_cny_rate,round_up)
 SELECT id,$2,$3,$4,$5,$6 FROM eligible ON CONFLICT DO NOTHING RETURNING id
 ) SELECT CASE WHEN EXISTS(SELECT FROM eligible) THEN COALESCE((SELECT id FROM inserted),0) ELSE -1 END`, userID, name, q.Registration, q.Renewal, cfg.USDToCNYRate, cfg.RoundUp).Scan(&id)
	if err != nil {
		return 0, err
	}
	if id < 0 {
		return 0, errDomainFunds
	}
	if id == 0 {
		return 0, infraerrors.Conflict("DOMAIN_DUPLICATE", "该域名已有申请或已购入")
	}
	return id, nil
}

// userID is taken from the authenticated subject. Only the admin list uses zero.
func (s *DomainService) Applications(ctx context.Context, userID int64, status string, page, size int) ([]DomainApplication, int64, error) {
	const where = ` FROM domain_applications a JOIN users u ON u.id=a.user_id
 WHERE ($1::bigint=0 OR a.user_id=$1) AND ($2='' OR a.status=$2)`
	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT count(*)"+where, userID, status).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := " ORDER BY a.id DESC"
	if userID != 0 && status == "" {
		// Keep each status together across page boundaries in the user's grouped view.
		order = " ORDER BY a.status, a.id DESC"
	}
	rows, err := s.db.QueryContext(ctx, `SELECT a.id,a.user_id,a.domain,a.registration,a.renewal,a.usd_to_cny_rate,a.round_up,a.status,a.created_at,a.reviewed_at,a.review_note,
 CASE WHEN $1::bigint=0 THEN u.email ELSE '' END,CASE WHEN $1::bigint=0 THEN a.reviewed_by END,a.balance_after,
 u.deleted_at IS NULL AND u.balance>=a.registration`+where+order+` LIMIT $3 OFFSET $4`, userID, status, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []DomainApplication{}
	for rows.Next() {
		var a DomainApplication
		if err = rows.Scan(&a.ID, &a.UserID, &a.Domain, &a.Registration, &a.Renewal, &a.USDToCNYRate, &a.RoundUp, &a.Status, &a.CreatedAt, &a.ReviewedAt, &a.Note, &a.Email, &a.ReviewedBy, &a.BalanceAfter, &a.CanPay); err != nil {
			return nil, 0, err
		}
		items = append(items, a)
	}
	return items, total, rows.Err()
}

// The conditional transition locks the pending row. A failed debit or ledger write rolls it back.
func (s *DomainService) Review(ctx context.Context, id, adminID int64, status, note string) error {
	note = strings.TrimSpace(note)
	if (status != "purchased" && status != "rejected") || utf8.RuneCountInString(note) > 500 || (status == "rejected" && note == "") {
		return infraerrors.BadRequest("DOMAIN_REVIEW", "请检查处理结果，拒绝申请时需填写原因")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var userID int64
	var name, amount string
	err = tx.QueryRowContext(ctx, `UPDATE domain_applications SET status=$2,reviewed_by=$3,reviewed_at=now(),review_note=$4
 WHERE id=$1 AND status='pending' RETURNING user_id,domain,registration`, id, status, adminID, note).Scan(&userID, &name, &amount)
	if errors.Is(err, sql.ErrNoRows) {
		return infraerrors.Conflict("DOMAIN_CLOSED", "该申请已处理或不存在")
	}
	if err != nil {
		return err
	}
	if status == "purchased" {
		code, err := GenerateRedeemCode()
		if err != nil {
			return err
		}
		memo := fmt.Sprintf("域名代购 #%d %s · 管理员 #%d", id, name, adminID)
		var remaining string
		err = tx.QueryRowContext(ctx, `UPDATE users SET balance=balance-$1::numeric,updated_at=now()
 WHERE id=$2 AND deleted_at IS NULL AND balance>=$1::numeric RETURNING balance`, amount, userID).Scan(&remaining)
		if errors.Is(err, sql.ErrNoRows) {
			return errDomainFunds
		}
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO redeem_codes(code,type,value,status,used_by,used_at,notes)
 VALUES ($1,'admin_balance',-$2::numeric,'used',$3,now(),$4)`, code, amount, userID, memo); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE domain_applications SET balance_after=$1 WHERE id=$2`, remaining, id); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if status == "purchased" {
		cacheCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		s.invalidate(cacheCtx, userID)
	}
	return nil
}
