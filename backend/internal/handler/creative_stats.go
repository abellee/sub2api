package handler

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/gin-gonic/gin"
)

type creativeDailyStats struct {
	Date         string `json:"date"`
	Timezone     string `json:"timezone"`
	Total        int64  `json:"total"`
	Succeeded    int64  `json:"succeeded"`
	Failed       int64  `json:"failed"`
	Pending      int64  `json:"pending"`
	Images       int64  `json:"images"`
	Videos       int64  `json:"videos"`
	Unclassified int64  `json:"unclassified"`
}

func (x *Creative) adminStats(c *gin.Context) {
	stats, err := x.dailyStats(c.Request.Context(), timezone.Today())
	if err != nil {
		response.Error(c, 503, "创作 MCP 统计读取失败")
		return
	}
	response.Success(c, stats)
}

func (x *Creative) dailyStats(ctx context.Context, start time.Time) (creativeDailyStats, error) {
	// Jobs and receipts partition the same operation IDs. A client may stop polling
	// before the terminal callback, so also check ready files and signed failure reports.
	const query = `WITH calls AS (
        SELECT user_id,key_id,task_id,kind,status FROM creative_mcp_jobs WHERE created_at >= $1 AND created_at < $2
        UNION ALL
        SELECT user_id,key_id,task_id,kind,status FROM creative_mcp_receipts WHERE created_at >= $1 AND created_at < $2
    ), results AS (
        SELECT coalesce(nullif(c.kind,''),split_part(f.content_type,'/',1)) AS kind,
            CASE WHEN c.status='completed' OR f.ready THEN 'completed'
                 WHEN c.status='failed' OR EXISTS (
                     SELECT 1 FROM ops_error_logs e WHERE e.request_id=c.task_id
                     AND e.user_id=c.user_id AND e.api_key_id=c.key_id
                     AND e.error_source='mcp' AND e.error_phase='upstream'
                 ) THEN 'failed' END AS outcome
        FROM calls c
        LEFT JOIN LATERAL (
            SELECT ready,content_type FROM media_generation_files
            WHERE task_id=c.task_id AND user_id=c.user_id AND api_key_id=c.key_id AND ready
              AND (c.kind='' OR c.status NOT IN ('completed','failed'))
            ORDER BY file_id LIMIT 1
        ) f ON true
    )
    SELECT count(*), count(*) FILTER (WHERE outcome='completed'), count(*) FILTER (WHERE outcome='failed'),
           count(*) FILTER (WHERE kind IN ('image','edit')), count(*) FILTER (WHERE kind IN ('video','animate'))
    FROM results`
	s := creativeDailyStats{Date: start.Format(time.DateOnly), Timezone: start.Location().String()}
	err := x.db.QueryRowContext(ctx, query, start, start.AddDate(0, 0, 1)).Scan(&s.Total, &s.Succeeded, &s.Failed, &s.Images, &s.Videos)
	s.Pending = s.Total - s.Succeeded - s.Failed
	s.Unclassified = s.Total - s.Images - s.Videos
	return s, err
}
