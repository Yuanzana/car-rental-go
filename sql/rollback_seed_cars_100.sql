-- 回滚 sql/seed_cars_100.sql 插入的 100 辆测试车（商户 1、车牌 沪A·T%）。
-- 已产生关联订单的车辆会保留，避免误删交易数据；对应日历/图集/收藏/预约/评价一并清理。
-- 执行：docker exec -i car-rental-go-mysql sh -c 'export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"; mysql -uroot --default-character-set=utf8mb4 car_rental' < sql/rollback_seed_cars_100.sql
USE car_rental;
SET NAMES utf8mb4;

DROP TEMPORARY TABLE IF EXISTS tmp_rollback_car_ids;
CREATE TEMPORARY TABLE tmp_rollback_car_ids (
  id BIGINT NOT NULL PRIMARY KEY
) ENGINE=InnoDB;

INSERT INTO tmp_rollback_car_ids (id)
SELECT c.id
  FROM car c
 WHERE c.merchant_id = 1
   AND c.plate_no LIKE '沪A·T%'
   AND NOT EXISTS (SELECT 1 FROM rental_order o WHERE o.car_id = c.id);

SELECT COUNT(*) AS rollback_candidates FROM tmp_rollback_car_ids;

START TRANSACTION;
DELETE FROM car_calendar WHERE car_id IN (SELECT id FROM tmp_rollback_car_ids);
DELETE FROM car_image WHERE car_id IN (SELECT id FROM tmp_rollback_car_ids);
DELETE FROM favorite WHERE car_id IN (SELECT id FROM tmp_rollback_car_ids);
DELETE FROM appointment WHERE car_id IN (SELECT id FROM tmp_rollback_car_ids);
DELETE FROM car_review WHERE car_id IN (SELECT id FROM tmp_rollback_car_ids);
DELETE FROM car WHERE id IN (SELECT id FROM tmp_rollback_car_ids);
COMMIT;

SELECT COUNT(*) AS remaining_seed_cars
  FROM car
 WHERE merchant_id = 1 AND plate_no LIKE '沪A·T%';
DROP TEMPORARY TABLE IF EXISTS tmp_rollback_car_ids;
