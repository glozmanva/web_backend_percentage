package handler

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"

	"deposit_month/internal/app/ds"
	"deposit_month/internal/app/session"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func validateDepositMonthFile(
	header *multipart.FileHeader,
	kind string,
) error {
	file, err := header.Open()
	if err != nil {
		return fmt.Errorf("не удалось открыть файл")
	}
	defer file.Close()

	buffer := make([]byte, 512)

	n, err := file.Read(buffer)
	if err != nil && err != io.EOF {
		return fmt.Errorf("не удалось прочитать файл")
	}

	if n == 0 {
		return fmt.Errorf("файл пустой")
	}

	contentType := http.DetectContentType(buffer[:n])

	if kind == "image" {
		allowed := map[string]bool{
			"image/jpeg": true,
			"image/png":  true,
			"image/gif":  true,
			"image/webp": true,
		}

		if !allowed[contentType] {
			return fmt.Errorf(
				"файл image должен быть изображением",
			)
		}
	}

	if kind == "video" {
		allowed := map[string]bool{
			"video/mp4":       true,
			"video/webm":      true,
			"video/quicktime": true,
		}

		if !allowed[contentType] {
			return fmt.Errorf(
				"файл video должен быть видео",
			)
		}
	}

	return nil
}

// @Summary Список опубликованных расчётных месяцев
// @ID getDepositMonths
// @Description Фильтрация включительно по числу дней; min_days_count не должен превышать max_days_count. Чтение публичное; при наличии Bearer JWT персональные поля относятся к вошедшему пользователю, иначе равны 0.
// @Tags deposit-months
// @Produce json
// @Param min_days_count query int false "Минимальное число дней" minimum(28) maximum(31) default(28)
// @Param max_days_count query int false "Максимальное число дней" minimum(28) maximum(31) default(31)
// @Param page query int false "Номер страницы" minimum(1) maximum(2147483647) default(1)
// @Param limit query int false "Карточек на странице" minimum(1) maximum(100) default(10)
// @Success 200 {object} dto.DepositMonthPageResponse "Страница и общее число совпадений; пустая страница содержит data: []"
// @Failure 400 {object} dto.ErrorResponse "Некорректные фильтры или параметры пагинации"
// @Failure 500 {object} dto.ErrorResponse "Ошибка репозитория"
// @Param Authorization header string false "Необязательный Bearer <access_token> для персональных полей"
// @Router /deposit-months [get]
func (h *Handler) GetDepositMonthsAPI(
	ctx *gin.Context,
) {
	minDaysCount := 28
	maxDaysCount := 31

	if value := ctx.Query("min_days_count"); value != "" {
		parsed, err := strconv.Atoi(value)

		if err != nil ||
			parsed < 28 ||
			parsed > 31 {
			ctx.JSON(
				http.StatusBadRequest,
				gin.H{
					"error": "некорректный min_days_count",
				},
			)
			return
		}

		minDaysCount = parsed
	}

	if value := ctx.Query("max_days_count"); value != "" {
		parsed, err := strconv.Atoi(value)

		if err != nil ||
			parsed < 28 ||
			parsed > 31 {
			ctx.JSON(
				http.StatusBadRequest,
				gin.H{
					"error": "некорректный max_days_count",
				},
			)
			return
		}

		maxDaysCount = parsed
	}

	if minDaysCount > maxDaysCount {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "min_days_count больше max_days_count",
			},
		)
		return
	}

	page, err := strconv.ParseInt(ctx.DefaultQuery("page", "1"), 10, 32)
	if err != nil || page < 1 {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "page должен быть целым числом от 1 до 2147483647"})
		return
	}
	limit, err := strconv.Atoi(ctx.DefaultQuery("limit", "10"))
	if err != nil || limit < 1 || limit > 100 {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "limit должен быть целым числом от 1 до 100"})
		return
	}

	depositMonths, total, err :=
		h.Repository.GetPublishedDepositMonthsAPI(
			ctx.Request.Context(),
			minDaysCount,
			maxDaysCount,
			currentAPIUserID(ctx),
			limit,
			(page-1)*int64(limit),
		)

	if err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	ctx.JSON(
		http.StatusOK,
		gin.H{"data": depositMonths, "total": total, "page": page, "limit": limit},
	)
}

// @Summary Запись ленты
// @ID getDepositMonthFeed
// @Description С feed_session Redis хранит случайную последовательность до 100 карточек. Без id возвращается первая карточка сессии, с next=true — следующая, с обновлением набора после последней. Прямой запрос по id возвращает указанную карточку. Без feed_session применяется порядок по ID.
// @Tags deposit-months
// @Produce json
// @Param id query int false "Положительный ID записи; без параметра — первая запись" minimum(1) example(1)
// @Param next query bool false "false — текущая запись; true — следующая" default(false)
// @Param feed_session query string false "UUID сессии ленты гостя или вошедшего пользователя" format(uuid)
// @Success 200 {object} dto.DepositMonthWithLikesResponse
// @Failure 400 {object} dto.ErrorResponse "Некорректный id или next"
// @Failure 404 {object} dto.ErrorResponse "Опубликованная запись не найдена"
// @Failure 500 {object} dto.ErrorResponse "Ошибка репозитория"
// @Failure 503 {object} dto.ErrorResponse "Не удалось получить сессионную ленту"
// @Param Authorization header string false "Необязательный Bearer <access_token> для персональных полей"
// @Router /deposit-months/feed [get]
func (h *Handler) GetDepositMonthFeedAPI(
	ctx *gin.Context,
) {
	depositMonthID := 0
	if idValue, present := ctx.Request.URL.Query()["id"]; present {
		parsed, err := strconv.Atoi(idValue[0])
		if err != nil || parsed <= 0 {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "некорректный id"})
			return
		}
		depositMonthID = parsed
	}
	next := false
	if nextValue, present := ctx.Request.URL.Query()["next"]; present {
		parsed, err := strconv.ParseBool(nextValue[0])
		if err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "next должен быть true или false"})
			return
		}
		next = parsed
	}

	userID := currentAPIUserID(ctx)
	var depositMonth ds.DepositMonthSerializer
	var err error
	if rawSession, present := ctx.GetQuery("feed_session"); present {
		sid, parseErr := uuid.Parse(rawSession)
		if parseErr != nil || sid == uuid.Nil || rawSession != sid.String() {
			ctx.JSON(http.StatusBadRequest, gin.H{"error": "некорректный feed_session"})
			return
		}
		ctx.Header("Cache-Control", "no-store")
		if depositMonthID == 0 || next {
			depositMonth, err = h.sessionFeedCard(ctx, sid.String(), userID, depositMonthID)
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				ctx.JSON(http.StatusServiceUnavailable, gin.H{"error": "не удалось получить сессионную ленту"})
				return
			}
		} else {
			depositMonth, err = h.Repository.GetFeedDepositMonthAPI(depositMonthID, false, userID)
		}
	} else {
		depositMonth, err = h.Repository.GetFeedDepositMonthAPI(depositMonthID, next, userID)
	}

	if errors.Is(
		err,
		gorm.ErrRecordNotFound,
	) {
		ctx.JSON(
			http.StatusNotFound,
			gin.H{
				"error": "опубликованная запись не найдена",
			},
		)
		return
	}

	if err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	ctx.JSON(
		http.StatusOK,
		depositMonth,
	)
}

func (h *Handler) sessionFeedCard(ctx *gin.Context, sid string, userID, afterID int) (ds.DepositMonthSerializer, error) {
	if h.Feed == nil {
		return ds.DepositMonthSerializer{}, errors.New("Redis feed is unavailable")
	}
	request := ctx.Request.Context()
	for range session.FeedBatchSize + 1 {
		id, err := h.Feed.FeedCard(request, h.FeedDB, sid, userID, afterID, func(previous []int) ([]int, error) {
			return h.Repository.SamplePublishedDepositMonthIDs(request, session.FeedBatchSize, previous)
		})
		if err != nil {
			return ds.DepositMonthSerializer{}, err
		}
		if id == 0 {
			break
		}
		card, err := h.Repository.GetFeedDepositMonthAPI(id, false, userID)
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return card, err
		}
		// A card can be deleted after the session batch has been created.
		afterID = id
	}
	return ds.DepositMonthSerializer{}, gorm.ErrRecordNotFound
}

// @Summary Черновик текущего пользователя
// @ID getDepositMonthDraft
// @Description Возвращает черновик вошедшего пользователя.
// @Tags deposit-months
// @Produce json
// @Success 200 {object} dto.DepositMonthResponse
// @Failure 404 {object} dto.ErrorResponse "Черновик не найден"
// @Failure 500 {object} dto.ErrorResponse "Ошибка репозитория"
// @Failure 401 {object} dto.ErrorResponse "Токен отсутствует, истёк или отозван"
// @Failure 403 {object} dto.ErrorResponse "Недостаточно прав"
// @Failure 503 {object} dto.ErrorResponse "Redis недоступен"
// @Security BearerAuth
// @Router /deposit-months/draft [get]
func (h *Handler) GetDraftDepositMonthAPI(
	ctx *gin.Context,
) {
	depositMonth, err :=
		h.Repository.GetDraftDepositMonth(
			currentAPIUserID(ctx),
		)

	if err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	if depositMonth == nil {
		ctx.JSON(
			http.StatusNotFound,
			gin.H{
				"error": "черновик не найден",
			},
		)
		return
	}

	ctx.JSON(
		http.StatusOK,
		depositMonth,
	)
}

// @Summary Создать черновик с изображением и видео
// @ID createDepositMonthDraft
// @Description У вошедшего пользователя может быть один черновик. Все три поля обязательны. Тип файлов проверяется по содержимому.
// @Tags deposit-months
// @Accept multipart/form-data
// @Produce json
// @Param name formData string true "Название расчётного месяца"
// @Param image formData file true "Изображение: JPEG, PNG, GIF или WebP"
// @Param video formData file true "Видео: MP4, WebM или QuickTime"
// @Success 201 {object} dto.DepositMonthResponse "Созданный черновик с URL файлов в MinIO"
// @Failure 400 {object} dto.ErrorResponse "Некорректная форма, отсутствующее поле или неподдерживаемый файл"
// @Failure 409 {object} dto.ErrorResponse "У пользователя уже есть черновик"
// @Failure 500 {object} dto.ErrorResponse "Ошибка PostgreSQL или MinIO"
// @Failure 401 {object} dto.ErrorResponse "Токен отсутствует, истёк или отозван"
// @Failure 403 {object} dto.ErrorResponse "Недостаточно прав"
// @Failure 503 {object} dto.ErrorResponse "Redis недоступен"
// @Security BearerAuth
// @Router /deposit-months [post]
func (h *Handler) CreateDepositMonthAPI(
	ctx *gin.Context,
) {
	currentUserID :=
		currentAPIUserID(ctx)

	existingDraft, err :=
		h.Repository.GetDraftDepositMonth(
			currentUserID,
		)

	if err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	if existingDraft != nil {
		ctx.JSON(
			http.StatusConflict,
			gin.H{
				"error": "у пользователя уже есть черновик",
			},
		)
		return
	}

	err = ctx.Request.ParseMultipartForm(
		64 << 20,
	)

	if err != nil {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "некорректная multipart-форма",
			},
		)
		return
	}

	name := ctx.Request.FormValue("name")

	if name == "" {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "поле name обязательно",
			},
		)
		return
	}

	imageHeader, err :=
		ctx.FormFile("image")

	if err != nil {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "файл image обязателен",
			},
		)
		return
	}

	videoHeader, err :=
		ctx.FormFile("video")

	if err != nil {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "файл video обязателен",
			},
		)
		return
	}

	if err := validateDepositMonthFile(
		imageHeader,
		"image",
	); err != nil {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	if err := validateDepositMonthFile(
		videoHeader,
		"video",
	); err != nil {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	depositMonth, err :=
		h.Repository.CreateDraft(
			name,
			currentUserID,
		)

	if err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	err =
		h.Repository.AddOrReplaceDepositMonthImage(
			depositMonth.ID,
			imageHeader,
		)

	if err != nil {
		_ = h.Repository.DeleteDepositMonthAPI(
			depositMonth.ID,
			currentUserID,
		)

		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	err =
		h.Repository.AddOrReplaceDepositMonthVideo(
			depositMonth.ID,
			videoHeader,
		)

	if err != nil {
		_ = h.Repository.DeleteDepositMonthAPI(
			depositMonth.ID,
			currentUserID,
		)

		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	depositMonth, err =
		h.Repository.GetDraftDepositMonth(
			currentUserID,
		)

	if err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	ctx.JSON(
		http.StatusCreated,
		depositMonth,
	)
}

// @Summary Заполнить и опубликовать черновик
// @ID publishDepositMonthDraft
// @Description Публикует черновик вошедшего пользователя и заполняет formed_at.
// @Tags deposit-months
// @Accept json
// @Produce json
// @Param request body dto.PublishDepositMonthRequest true "Поля для публикации"
// @Success 200 {object} dto.DepositMonthResponse
// @Failure 400 {object} dto.ErrorResponse "Некорректный JSON или значения полей"
// @Failure 404 {object} dto.ErrorResponse "Черновик не найден"
// @Failure 500 {object} dto.ErrorResponse "Ошибка репозитория"
// @Failure 401 {object} dto.ErrorResponse "Токен отсутствует, истёк или отозван"
// @Failure 403 {object} dto.ErrorResponse "Недостаточно прав"
// @Failure 503 {object} dto.ErrorResponse "Redis недоступен"
// @Security BearerAuth
// @Router /deposit-months/draft [put]
func (h *Handler) PublishDepositMonthAPI(
	ctx *gin.Context,
) {
	var request struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		MonthNumber int16  `json:"month_number"`
		DaysCount   int16  `json:"days_count"`
	}

	if err := ctx.ShouldBindJSON(&request); err != nil {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "некорректное тело запроса",
			},
		)
		return
	}

	if request.Name == "" ||
		request.Description == "" {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "name и description обязательны",
			},
		)
		return
	}

	if request.MonthNumber < 1 ||
		request.MonthNumber > 12 {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "month_number должен быть от 1 до 12",
			},
		)
		return
	}

	if request.DaysCount < 28 ||
		request.DaysCount > 31 {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "days_count должен быть от 28 до 31",
			},
		)
		return
	}

	currentUserID :=
		currentAPIUserID(ctx)

	draft, err :=
		h.Repository.GetDraftDepositMonth(
			currentUserID,
		)

	if err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	if draft == nil {
		ctx.JSON(
			http.StatusNotFound,
			gin.H{
				"error": "черновик не найден",
			},
		)
		return
	}

	draftID := draft.ID

	err = h.Repository.PublishDraft(
		currentUserID,
		request.Name,
		request.Description,
		request.MonthNumber,
		request.DaysCount,
	)

	if errors.Is(
		err,
		gorm.ErrRecordNotFound,
	) {
		ctx.JSON(
			http.StatusNotFound,
			gin.H{
				"error": "черновик не найден",
			},
		)
		return
	}

	if err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	publishedDepositMonth, err :=
		h.Repository.GetDepositMonthByID(
			draftID,
		)

	if err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	ctx.JSON(
		http.StatusOK,
		publishedDepositMonth,
	)
}

// @Summary Логически удалить свой черновик или опубликованную запись
// @ID deleteDepositMonth
// @Description Устанавливает status=deleted для записи вошедшего пользователя.
// @Tags deposit-months
// @Produce json
// @Param id path int true "Положительный ID записи" minimum(1)
// @Success 200 {object} dto.DeleteDepositMonthResponse
// @Failure 400 {object} dto.ErrorResponse "Некорректный id"
// @Failure 404 {object} dto.ErrorResponse "Запись не найдена, уже удалена или принадлежит другому пользователю"
// @Failure 500 {object} dto.ErrorResponse "Ошибка репозитория"
// @Failure 401 {object} dto.ErrorResponse "Токен отсутствует, истёк или отозван"
// @Failure 403 {object} dto.ErrorResponse "Недостаточно прав"
// @Failure 503 {object} dto.ErrorResponse "Redis недоступен"
// @Security BearerAuth
// @Router /deposit-months/{id} [delete]
func (h *Handler) DeleteDepositMonthAPI(
	ctx *gin.Context,
) {
	id, err := strconv.Atoi(
		ctx.Param("id"),
	)

	if err != nil || id <= 0 {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "некорректный id",
			},
		)
		return
	}

	err = h.Repository.DeleteDepositMonthAPI(
		id,
		currentAPIUserID(ctx),
	)

	if errors.Is(
		err,
		gorm.ErrRecordNotFound,
	) {
		ctx.JSON(
			http.StatusNotFound,
			gin.H{
				"error": "запись не найдена или принадлежит другому пользователю",
			},
		)
		return
	}

	if err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	ctx.JSON(
		http.StatusOK,
		gin.H{
			"id":     id,
			"status": "deleted",
		},
	)
}

// @Summary Установить или снять лайк
// @ID setDepositMonthLike
// @Description liked=1 устанавливает лайк вошедшего пользователя, liked=0 снимает. Повторная установка не создаёт дубликат.
// @Tags deposit-months
// @Accept json
// @Produce json
// @Param id path int true "Положительный ID опубликованной записи" minimum(1)
// @Param request body dto.LikeRequest true "Состояние лайка"
// @Success 200 {object} dto.LikeResponse
// @Failure 400 {object} dto.ErrorResponse "Некорректный id, JSON или liked (только 0/1)"
// @Failure 404 {object} dto.ErrorResponse "Опубликованная запись не найдена"
// @Failure 500 {object} dto.ErrorResponse "Ошибка репозитория"
// @Failure 401 {object} dto.ErrorResponse "Токен отсутствует, истёк или отозван"
// @Failure 403 {object} dto.ErrorResponse "Недостаточно прав"
// @Failure 503 {object} dto.ErrorResponse "Redis недоступен"
// @Security BearerAuth
// @Router /deposit-months/{id}/like [post]
func (h *Handler) SetDepositMonthLikeAPI(
	ctx *gin.Context,
) {
	id, err := strconv.Atoi(
		ctx.Param("id"),
	)

	if err != nil || id <= 0 {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "некорректный id",
			},
		)
		return
	}

	var request struct {
		Liked *int `json:"liked" binding:"required"`
	}

	if err := ctx.ShouldBindJSON(&request); err != nil {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "поле liked обязательно",
			},
		)
		return
	}

	if *request.Liked != 0 &&
		*request.Liked != 1 {
		ctx.JSON(
			http.StatusBadRequest,
			gin.H{
				"error": "liked может быть только 0 или 1",
			},
		)
		return
	}

	currentUserID :=
		currentAPIUserID(ctx)

	err = h.Repository.SetDepositMonthLike(
		id,
		currentUserID,
		*request.Liked,
	)

	if errors.Is(
		err,
		gorm.ErrRecordNotFound,
	) {
		ctx.JSON(
			http.StatusNotFound,
			gin.H{
				"error": "опубликованная услуга не найдена",
			},
		)
		return
	}

	if err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	depositMonth, err :=
		h.Repository.GetFeedDepositMonthAPI(
			id,
			false,
			currentUserID,
		)

	if err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{
				"error": err.Error(),
			},
		)
		return
	}

	ctx.JSON(
		http.StatusOK,
		gin.H{
			"id":        depositMonth.ID,
			"liked":     depositMonth.IsLiked,
			"likeCount": depositMonth.LikesCount,
		},
	)
}
